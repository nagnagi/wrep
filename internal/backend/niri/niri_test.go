package niri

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

// stubFixtures makes RunMsg serve the given payloads for the two queries
// Windows performs, and records every call's args.
func stubFixtures(t *testing.T, windowsJSON, workspacesJSON string) (calls *[][]string) {
	t.Helper()
	calls = &[][]string{}
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		*calls = append(*calls, append([]string{}, args...))
		switch strings.Join(args, " ") {
		case "--json windows":
			return []byte(windowsJSON), nil
		case "--json workspaces":
			return []byte(workspacesJSON), nil
		}
		return nil, errors.New("unexpected args: " + strings.Join(args, " "))
	})
	return calls
}

func TestWindowsFixtures(t *testing.T) {
	windowsJSON, err := os.ReadFile("testdata/windows.json")
	if err != nil {
		t.Fatal(err)
	}
	workspacesJSON, err := os.ReadFile("testdata/workspaces.json")
	if err != nil {
		t.Fatal(err)
	}
	calls := stubFixtures(t, string(windowsJSON), string(workspacesJSON))
	got, err := Backend{}.Windows()
	if err != nil {
		t.Fatal(err)
	}
	wantCalls := [][]string{{"--json", "windows"}, {"--json", "workspaces"}}
	if !reflect.DeepEqual(*calls, wantCalls) {
		t.Errorf("RunMsg calls = %v, want %v", *calls, wantCalls)
	}
	want := []window.Window{
		{ID: "2", Title: "niri - foot", AppID: "niriterm", Workspace: "web"},
		{ID: "3", Title: "niri - foot", AppID: "second", Workspace: "web"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Windows() =\n%+v\nwant\n%+v", got, want)
	}
}

// TestWindowsInline covers a window on an unnamed workspace (idx is used),
// a workspace with an empty name (idx is used), a window with null
// workspace_id, and a window with null title and app_id.
func TestWindowsInline(t *testing.T) {
	windowsJSON := `[
  {"id": 10, "title": null, "app_id": null, "workspace_id": 2},
  {"id": 11, "title": "titled", "app_id": "app", "workspace_id": null},
  {"id": 12, "title": "orphan", "app_id": "app2", "workspace_id": 99},
  {"id": 13, "title": "empty name", "app_id": "app3", "workspace_id": 3}
]`
	workspacesJSON := `[
  {"id": 1, "idx": 1, "name": "web"},
  {"id": 2, "idx": 5, "name": null},
  {"id": 3, "idx": 7, "name": ""}
]`
	stubFixtures(t, windowsJSON, workspacesJSON)
	got, err := Backend{}.Windows()
	if err != nil {
		t.Fatal(err)
	}
	want := []window.Window{
		{ID: "10", Title: "", AppID: "", Workspace: "5"},
		{ID: "11", Title: "titled", AppID: "app", Workspace: ""},
		{ID: "12", Title: "orphan", AppID: "app2", Workspace: ""},
		{ID: "13", Title: "empty name", AppID: "app3", Workspace: "7"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Windows() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestWindowsNoWindows(t *testing.T) {
	stubFixtures(t, `[]`, `[]`)
	got, err := Backend{}.Windows()
	if err != nil {
		t.Fatal(err)
	}
	if len(got) != 0 {
		t.Errorf("Windows() = %+v, want empty", got)
	}
}

func TestWindowsRunMsgError(t *testing.T) {
	boom := errors.New("boom")
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "--json windows" {
			return nil, boom
		}
		return []byte(`[]`), nil
	})
	if _, err := (Backend{}).Windows(); !errors.Is(err, boom) {
		t.Errorf("windows failure: err = %v, want %v", err, boom)
	}

	stubRunMsg(t, func(args ...string) ([]byte, error) {
		if strings.Join(args, " ") == "--json workspaces" {
			return nil, boom
		}
		return []byte(`[]`), nil
	})
	if _, err := (Backend{}).Windows(); !errors.Is(err, boom) {
		t.Errorf("workspaces failure: err = %v, want %v", err, boom)
	}
}

func TestWindowsInvalidJSON(t *testing.T) {
	stubFixtures(t, `{not json`, `[]`)
	if _, err := (Backend{}).Windows(); err == nil {
		t.Error("invalid windows JSON: Windows() = nil, want error")
	}

	stubFixtures(t, `[]`, `[{"id": }]`)
	if _, err := (Backend{}).Windows(); err == nil {
		t.Error("invalid workspaces JSON: Windows() = nil, want error")
	}
}

func TestFocus(t *testing.T) {
	var gotArgs []string
	calls := 0
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		calls++
		gotArgs = args
		return []byte(`{"success": true}`), nil
	})
	if err := (Backend{}).Focus("42"); err != nil {
		t.Fatal(err)
	}
	if calls != 1 {
		t.Errorf("RunMsg called %d times, want 1", calls)
	}
	if want := []string{"action", "focus-window", "--id", "42"}; !reflect.DeepEqual(gotArgs, want) {
		t.Errorf("args = %v, want %v", gotArgs, want)
	}
}

func TestFocusError(t *testing.T) {
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		return nil, errors.New("no such window")
	})
	if err := (Backend{}).Focus("999"); err == nil || err.Error() != "no such window" {
		t.Errorf("err = %v, want no such window", err)
	}
}

func TestFocusRejectsInvalidID(t *testing.T) {
	stubRunMsg(t, func(args ...string) ([]byte, error) {
		t.Error("must not call niri for an invalid id")
		return nil, nil
	})
	for _, bad := range []string{"", "abc", "1; rm -rf /", "42\n", "-1", "0x10"} {
		if err := (Backend{}).Focus(bad); err == nil {
			t.Errorf("Focus(%q) = nil, want error", bad)
		}
	}
}

// installFakeNiri puts a fake niri script first in PATH and returns the
// path of the file the script can write its argv to (LOGPATH in the
// script is replaced with it).
func installFakeNiri(t *testing.T, script string) (log string) {
	t.Helper()
	dir := t.TempDir()
	log = filepath.Join(dir, "argv.log")
	script = strings.ReplaceAll(script, "LOGPATH", log)
	if err := os.WriteFile(filepath.Join(dir, "niri"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))
	return log
}

// TestRunMsgArgv runs the real RunMsg against a fake niri that records its
// argv, to catch argument-construction bugs.
func TestRunMsgArgv(t *testing.T) {
	log := installFakeNiri(t, "#!/bin/sh\nprintf '%s\\n' \"$@\" > LOGPATH\necho '[]'\n")
	out, err := RunMsg("--json", "windows")
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if want := "msg\n--json\nwindows\n"; string(data) != want {
		t.Errorf("argv = %q, want %q", string(data), want)
	}
	if string(out) != "[]\n" {
		t.Errorf("stdout = %q, want %q", out, "[]\n")
	}
}

// TestRunMsgFailureStderr checks that stderr wins over stdout in the error
// detail when both are present.
func TestRunMsgFailureStderr(t *testing.T) {
	installFakeNiri(t, `#!/bin/sh
echo 'ignored stdout'
echo '  no running niri  ' >&2
exit 1
`)
	_, err := RunMsg("--json", "windows")
	if err == nil {
		t.Fatal("RunMsg = nil, want error")
	}
	want := "niri msg --json windows failed: no running niri"
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err.Error(), want)
	}
}

// TestRunMsgFailureStdout checks that stdout is the detail when stderr is
// empty, and that multi-word args are joined with spaces.
func TestRunMsgFailureStdout(t *testing.T) {
	installFakeNiri(t, `#!/bin/sh
printf '  unknown window  \n'
exit 1
`)
	err := (Backend{}).Focus("7")
	if err == nil {
		t.Fatal("Focus(7) = nil, want error")
	}
	want := "niri msg action focus-window --id 7 failed: unknown window"
	if err.Error() != want {
		t.Errorf("err = %q, want %q", err.Error(), want)
	}
}
