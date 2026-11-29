package hyprland

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"wrep/internal/window"
)

const sampleClientsJSON = `[
  {"address": "0xaaa", "mapped": true, "hidden": false, "workspace": {"id": 1, "name": "1"},
   "monitor": 0, "class": "footclient", "title": "~ - foot", "pid": 2338, "focusHistoryID": 0},
  {"address": "0xbbb", "mapped": true, "hidden": false, "workspace": {"id": -98, "name": "special:magic"},
   "monitor": -1, "class": "org.mozilla.Thunderbird", "title": "Inbox", "focusHistoryID": 1},
  {"address": "0xccc", "mapped": true, "hidden": true, "workspace": {"id": 1, "name": "1"},
   "monitor": 0, "class": "kitty", "title": "grouped", "focusHistoryID": 2},
  {"address": "0xddd", "mapped": false, "workspace": {"id": 1, "name": "1"},
   "monitor": 0, "class": "x", "title": "unmapped", "focusHistoryID": 3, "stableId": "18000029"}
]`

func stubRunJSON(t *testing.T, fn func(args ...string) ([]byte, error)) {
	t.Helper()
	orig := RunJSON
	RunJSON = fn
	t.Cleanup(func() { RunJSON = orig })
}

func stubRunDispatch(t *testing.T, fn func(dispatcher string, args ...string) error) {
	t.Helper()
	orig := RunDispatch
	RunDispatch = fn
	t.Cleanup(func() { RunDispatch = orig })
}

func TestWindows(t *testing.T) {
	var gotArgs []string
	stubRunJSON(t, func(args ...string) ([]byte, error) {
		gotArgs = args
		return []byte(sampleClientsJSON), nil
	})
	got, err := Backend{}.Windows()
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotArgs, []string{"clients"}) {
		t.Errorf("args = %v, want [clients]", gotArgs)
	}
	want := []window.Window{
		{ID: "0xaaa", Title: "~ - foot", AppID: "footclient", Workspace: "1"},
		{ID: "0xbbb", Title: "Inbox", AppID: "org.mozilla.Thunderbird", Workspace: "special:magic", Hidden: true},
		{ID: "0xccc", Title: "grouped", AppID: "kitty", Workspace: "1", Hidden: true},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Windows() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestWindowsEmpty(t *testing.T) {
	stubRunJSON(t, func(args ...string) ([]byte, error) { return []byte(""), nil })
	windows, err := Backend{}.Windows()
	if err != nil || windows != nil {
		t.Errorf("Windows() = %v, %v; want nil, nil", windows, err)
	}
}

func TestWindowsError(t *testing.T) {
	stubRunJSON(t, func(args ...string) ([]byte, error) { return nil, errors.New("boom") })
	if _, err := (Backend{}).Windows(); err == nil || err.Error() != "boom" {
		t.Errorf("err = %v, want boom", err)
	}
}

func TestFocusLegacySyntax(t *testing.T) {
	var calls [][]string
	stubRunDispatch(t, func(dispatcher string, args ...string) error {
		calls = append(calls, append([]string{dispatcher}, args...))
		return nil
	})
	if err := (Backend{}).Focus("0xaaa"); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 1 || calls[0][0] != "focuswindow" || calls[0][1] != "address:0xaaa" {
		t.Errorf("calls = %v", calls)
	}
}

func TestFocusLuaFallback(t *testing.T) {
	var calls [][]string
	stubRunDispatch(t, func(dispatcher string, args ...string) error {
		calls = append(calls, append([]string{dispatcher}, args...))
		if dispatcher == "focuswindow" {
			return errors.New("lua syntax error")
		}
		return nil
	})
	if err := (Backend{}).Focus("0xAAA123"); err != nil {
		t.Fatal(err)
	}
	if len(calls) != 2 {
		t.Fatalf("calls = %v", calls)
	}
	if want := `hl.dsp.focus({ window = "address:0xAAA123" })`; calls[1][0] != want {
		t.Errorf("lua call = %q, want %q", calls[1][0], want)
	}
}

func TestFocusRejectsInvalidAddress(t *testing.T) {
	stubRunDispatch(t, func(dispatcher string, args ...string) error {
		t.Error("must not dispatch for invalid address")
		return nil
	})
	for _, bad := range []string{"0xZZ", "address:0x1; os.execute('x')", "", "0x1\n"} {
		if err := (Backend{}).Focus(bad); err == nil {
			t.Errorf("Focus(%q) = nil, want error", bad)
		}
	}
}

func TestFocusError(t *testing.T) {
	stubRunDispatch(t, func(dispatcher string, args ...string) error {
		return errors.New("no such window")
	})
	if err := (Backend{}).Focus("0xdead"); err == nil {
		t.Error("want error")
	}
}

// TestRunDispatchArgv runs the real RunDispatch against a fake hyprctl binary
// that records its argv, to catch argument-construction bugs.
func TestRunDispatchArgv(t *testing.T) {
	dir := t.TempDir()
	log := filepath.Join(dir, "argv.log")
	script := "#!/bin/sh\nprintf '%s\\n' \"$@\" > " + log + "\n"
	if err := os.WriteFile(filepath.Join(dir, "hyprctl"), []byte(script), 0o755); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", dir+string(os.PathListSeparator)+os.Getenv("PATH"))

	if err := RunDispatch("focuswindow", "address:0x1"); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(log)
	if err != nil {
		t.Fatal(err)
	}
	if want := "dispatch\nfocuswindow\naddress:0x1\n"; string(data) != want {
		t.Errorf("argv = %q, want %q", string(data), want)
	}
}
