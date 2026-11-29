package sway

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"wrep/internal/window"
)

// stubRunMsg replaces RunMsg for the duration of a test.
func stubRunMsg(t *testing.T, fn func(args ...string) ([]byte, error)) {
	t.Helper()
	orig := RunMsg
	RunMsg = fn
	t.Cleanup(func() { RunMsg = orig })
}

func TestWindows(t *testing.T) {
	fixture, err := os.ReadFile("testdata/get_tree.json")
	if err != nil {
		t.Fatal(err)
	}
	var gotArgs []string
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		gotArgs = args
		return fixture, nil
	})
	got, err := Backend{}.Windows()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotArgs, []string{"-t", "get_tree"}) {
		t.Errorf("args = %v, want [-t get_tree]", gotArgs)
	}
	want := []window.Window{
		{ID: "6", Title: "wrep - foot", AppID: "second", Workspace: "", Hidden: true},
		{ID: "5", Title: "scratch - foot", AppID: "testterm", Workspace: "1"},
		{ID: "7", Title: "wrep - foot", AppID: "third", Workspace: "1"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Windows() =\n%+v\nwant\n%+v", got, want)
	}
}

// TestWindowsInline covers an XWayland window (null app_id,
// window_properties.class), a nested split container that is not a window
// itself, and the nodes-before-floating_nodes order.
func TestWindowsInline(t *testing.T) {
	tree := `{
  "id": 1, "type": "root", "nodes": [
    {"id": 2, "type": "output", "name": "out", "nodes": [
      {"id": 3, "type": "workspace", "name": "2", "nodes": [
        {"id": 4, "type": "con", "name": "split", "nodes": [
          {"id": 5, "type": "con", "name": "xwayland win", "app_id": null,
           "window_properties": {"class": "XWaylandApp", "instance": "xwaylandapp"}},
          {"id": 6, "type": "con", "name": "wayland win", "app_id": "waylandapp"}
        ]}
      ], "floating_nodes": [
        {"id": 7, "type": "floating_con", "name": "float", "app_id": "floater"}
      ]}
    ]}
  ]
}`
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		return []byte(tree), nil
	})
	got, err := Backend{}.Windows()
	if err != nil {
		t.Fatal(err)
	}
	want := []window.Window{
		{ID: "5", Title: "xwayland win", AppID: "XWaylandApp", Workspace: "2"},
		{ID: "6", Title: "wayland win", AppID: "waylandapp", Workspace: "2"},
		{ID: "7", Title: "float", AppID: "floater", Workspace: "2"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Windows() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestWindowsNoWindows(t *testing.T) {
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		return []byte(`{"id": 1, "type": "root", "nodes": []}`), nil
	})
	got, err := Backend{}.Windows()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("Windows() = %+v, want empty", got)
	}
}

func TestWindowsInvalidJSON(t *testing.T) {
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		return []byte(`{not json`), nil
	})
	if _, err := (Backend{}).Windows(); err == nil {
		t.Error("Windows() = nil, want error for invalid JSON")
	}
}

func TestWindowsError(t *testing.T) {
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		return nil, errors.New("boom")
	})
	if _, err := (Backend{}).Windows(); err == nil || err.Error() != "boom" {
		t.Errorf("err = %v, want boom", err)
	}
}

func TestFocus(t *testing.T) {
	var gotArgs []string
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		gotArgs = args
		return []byte(`[{"success": true}]`), nil
	})
	if err := (Backend{}).Focus("6"); err != nil {
		t.Fatal(err)
	}
	if want := []string{"[con_id=6] focus"}; !reflect.DeepEqual(gotArgs, want) {
		t.Errorf("args = %v, want %v", gotArgs, want)
	}
}

func TestFocusError(t *testing.T) {
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		return nil, errors.New("no matching node")
	})
	if err := (Backend{}).Focus("999"); err == nil || err.Error() != "no matching node" {
		t.Errorf("err = %v, want no matching node", err)
	}
}

func TestFocusRejectsInvalidID(t *testing.T) {
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		t.Error("must not call swaymsg for an invalid id")
		return nil, nil
	})
	for _, bad := range []string{"", "abc", "6] focus; exec", "6\n", "-1", "0x10"} {
		if err := (Backend{}).Focus(bad); err == nil {
			t.Errorf("Focus(%q) = nil, want error", bad)
		}
	}
}

// installFakeSwaymsg puts a fake swaymsg script first in PATH and returns
// the path of the file the script can write its argv to (LOGPATH in the
// script is replaced with it).
func installFakeSwaymsg(t *testing.T, script string) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "argv.log")
	script = strings.ReplaceAll(script, "LOGPATH", log)
	if err := os.WriteFile(filepath.Join(dir, "swaymsg"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// TestRunMsgArgv runs the real RunMsg against a fake swaymsg that records
// its argv, to catch argument-construction bugs.
func TestRunMsgArgv(t *testing.T) {
	log := installFakeSwaymsg(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > LOGPATH\n")
	out, err := RunMsg("-t", "get_tree")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if want := "-t\nget_tree\n"; string(data) != want {
		t.Errorf("argv = %q, want %q", string(data), want)
	}
	if len(out) != 0 {
		t.Errorf("stdout = %q, want empty", out)
	}
}

// TestRunMsgFailureJSON checks that a failing swaymsg (JSON error on
// stdout, empty stderr, exit 2) reports only the JSON error message.
func TestRunMsgFailureJSON(t *testing.T) {
	installFakeSwaymsg(t, `#!/bin/sh
printf '%s' '[{"success": false, "parse_error": false, "error": "No matching node."}]'
exit 2
`)
	err := (Backend{}).Focus("999")
	if err == nil {
		t.Fatal("Focus(999) = nil, want error")
	}
	want := `swaymsg [con_id=999] focus failed: No matching node.`
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err.Error(), want)
	}
}

func TestRunMsgFailureNonJSONStdout(t *testing.T) {
	installFakeSwaymsg(t, "#!/bin/sh\necho 'socket gone'\nexit 1\n")
	err := (Backend{}).Focus("1")
	if want := "swaymsg [con_id=1] focus failed: socket gone"; err == nil || err.Error() != want {
		t.Errorf("err = %v, want %q", err, want)
	}
}

// TestRunMsgFailureStderr checks that stderr wins over stdout in the
// error detail when both are present.
func TestRunMsgFailureStderr(t *testing.T) {
	installFakeSwaymsg(t, `#!/bin/sh
echo 'ignored stdout'
echo '  connection refused  ' >&2
exit 1
`)
	_, err := RunMsg("-t", "get_tree")
	if err == nil {
		t.Fatal("RunMsg = nil, want error")
	}
	want := "swaymsg -t get_tree failed: connection refused"
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err.Error(), want)
	}
}
