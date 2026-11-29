package cli

import (
	"bytes"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"errors"

	"wrep/internal/backend"
	"wrep/internal/launcher"
	"wrep/internal/window"
)

var fakeWindows = []window.Window{
	{ID: "0xaaa", Title: "~ - foot", AppID: "footclient", Workspace: "1"},
	{ID: "0xbbb", Title: "", AppID: "x", Workspace: "2", Hidden: true},
}

type fakeBackend struct {
	windows    []window.Window
	windowsErr error
	focused    *[]string
}

func (f fakeBackend) Windows() ([]window.Window, error) { return f.windows, f.windowsErr }

func (f fakeBackend) Focus(id string) error {
	*f.focused = append(*f.focused, id)
	return nil
}

// stubBackend makes every command use a fake backend. It returns the IDs
// passed to Focus and the backend names requested.
func stubBackend(t *testing.T) (focused, opened *[]string) {
	t.Helper()
	focused, opened = &[]string{}, &[]string{}
	orig := openBackend
	openBackend = func(name string) (backend.Backend, error) {
		*opened = append(*opened, name)
		return fakeBackend{windows: fakeWindows, focused: focused}, nil
	}
	t.Cleanup(func() { openBackend = orig })
	return focused, opened
}

func run(t *testing.T, args ...string) (int, string, string) {
	t.Helper()
	var stdout, stderr bytes.Buffer
	rc := Run(&stdout, &stderr, args)
	return rc, stdout.String(), stderr.String()
}

// isolateXDG points XDG_DATA_HOME/XDG_DATA_DIRS at empty temp dirs so icon
// resolution in tests does not depend on the host's real applications/icons.
func isolateXDG(t *testing.T) {
	t.Helper()
	t.Setenv("XDG_DATA_HOME", t.TempDir())
	t.Setenv("XDG_DATA_DIRS", t.TempDir())
}

func TestList(t *testing.T) {
	stubBackend(t)
	rc, out, _ := run(t, "list")
	if rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	want := " 1 ~ - foot\t0xaaa\n"
	if out != want {
		t.Errorf("list output = %q, want %q", out, want)
	}
}

func TestListFormatFull(t *testing.T) {
	stubBackend(t)
	rc, out, _ := run(t, "list", "--format", "full")
	if rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	want := " 1  ~ - foot - footclient\t0xaaa\n"
	if out != want {
		t.Errorf("list --format full = %q, want %q", out, want)
	}
}

func TestListInvalidFormat(t *testing.T) {
	stubBackend(t)
	rc, _, stderr := run(t, "list", "--format", "bogus")
	if rc != 2 || !strings.Contains(stderr, "invalid format") {
		t.Errorf("rc = %d, stderr = %q", rc, stderr)
	}
}

func TestListJSON(t *testing.T) {
	stubBackend(t)
	rc, out, _ := run(t, "list", "--json")
	if rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	var windows []window.Window
	if err := json.Unmarshal([]byte(out), &windows); err != nil {
		t.Fatalf("invalid JSON: %v", err)
	}
	if len(windows) != 1 || windows[0] != fakeWindows[0] {
		t.Errorf("windows = %+v", windows)
	}
	if !strings.Contains(out, `"app_id": "footclient"`) {
		t.Errorf("JSON lacks app_id: %s", out)
	}
}

func TestListAll(t *testing.T) {
	stubBackend(t)
	rc, out, _ := run(t, "list", "--all")
	if rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	if got := strings.Count(out, "\n"); got != 2 {
		t.Errorf("--all line count = %d, want 2", got)
	}
}

func TestSwitchFocusesSelected(t *testing.T) {
	focused, _ := stubBackend(t)
	origSelect := launcher.Select
	launcher.Select = func(name string, lines []string, prompt string) (string, error) {
		if len(lines) != 1 {
			t.Errorf("lines = %v", lines)
		}
		return lines[0], nil
	}
	t.Cleanup(func() { launcher.Select = origSelect })

	rc, _, _ := run(t, "switch", "--launcher", "fuzzel")
	if rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	if len(*focused) != 1 || (*focused)[0] != "0xaaa" {
		t.Errorf("focused = %v", *focused)
	}
}

func TestSwitchIconMetadata(t *testing.T) {
	stubBackend(t)
	isolateXDG(t)
	origSelect := launcher.Select
	var gotLines []string
	launcher.Select = func(name string, lines []string, prompt string) (string, error) {
		gotLines = lines
		return "", nil
	}
	t.Cleanup(func() { launcher.Select = origSelect })

	// fuzzel supports icons: metadata must be appended by default
	run(t, "switch", "--launcher", "fuzzel")
	if len(gotLines) != 1 || !strings.Contains(gotLines[0], "\x00icon\x1ffootclient") {
		t.Errorf("fuzzel lines = %q, want fallback icon metadata 'footclient'", gotLines)
	}
	// --icon=false disables it
	run(t, "switch", "--launcher", "fuzzel", "--icon=false")
	if strings.Contains(gotLines[0], "\x00icon") {
		t.Errorf("--icon=false lines = %q, want no icon metadata", gotLines)
	}
	// wofi does not support icons: no metadata even by default
	run(t, "switch", "--launcher", "wofi")
	if strings.Contains(gotLines[0], "\x00icon") {
		t.Errorf("wofi lines = %q, want no icon metadata", gotLines)
	}
	// --format full includes class
	run(t, "switch", "--launcher", "fuzzel", "--format", "full", "--icon=false")
	if !strings.HasPrefix(gotLines[0], " 1  ~ - foot - footclient\t") {
		t.Errorf("full format line = %q", gotLines[0])
	}
}

func TestSwitchIconMap(t *testing.T) {
	stubBackend(t)
	isolateXDG(t)
	origSelect := launcher.Select
	var gotLines []string
	launcher.Select = func(name string, lines []string, prompt string) (string, error) {
		gotLines = lines
		return "", nil
	}
	t.Cleanup(func() { launcher.Select = origSelect })

	dir := t.TempDir()
	path := filepath.Join(dir, "icons.conf")
	if err := os.WriteFile(path, []byte("footclient=myterm\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	rc, _, _ := run(t, "switch", "--launcher", "fuzzel", "--icon-map", path)
	if rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	if !strings.Contains(gotLines[0], "\x00icon\x1fmyterm") {
		t.Errorf("lines = %q, want user icon 'myterm'", gotLines)
	}

	// missing map file is an error
	rc, _, stderr := run(t, "switch", "--launcher", "fuzzel", "--icon-map", filepath.Join(dir, "nope.conf"))
	if rc != 1 || stderr == "" {
		t.Errorf("rc = %d, stderr = %q; want 1 with error", rc, stderr)
	}
}

func TestSwitchIconResolvedFromDesktop(t *testing.T) {
	stubBackend(t)
	home := t.TempDir()
	sys := t.TempDir()
	t.Setenv("XDG_DATA_HOME", home)
	t.Setenv("XDG_DATA_DIRS", sys)

	// The window class is "footclient"; its .desktop declares Icon=foot,
	// which exists as a themed icon file. The launcher line must carry the
	// resolved absolute path, not the class-derived name.
	appDir := filepath.Join(home, "applications")
	if err := os.MkdirAll(appDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(appDir, "foot.desktop"),
		[]byte("[Desktop Entry]\nIcon=foot\nStartupWMClass=footclient\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	iconPath := filepath.Join(home, "icons", "hicolor", "48x48", "apps", "foot.png")
	if err := os.MkdirAll(filepath.Dir(iconPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(iconPath, []byte("x"), 0o644); err != nil {
		t.Fatal(err)
	}

	origSelect := launcher.Select
	var gotLines []string
	launcher.Select = func(name string, lines []string, prompt string) (string, error) {
		gotLines = lines
		return "", nil
	}
	t.Cleanup(func() { launcher.Select = origSelect })

	rc, _, _ := run(t, "switch", "--launcher", "fuzzel")
	if rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	if len(gotLines) != 1 || !strings.Contains(gotLines[0], "\x00icon\x1f"+iconPath) {
		t.Errorf("lines = %q, want icon metadata with resolved path %q", gotLines, iconPath)
	}
}

func TestSwitchCancel(t *testing.T) {
	focused, _ := stubBackend(t)
	origSelect := launcher.Select
	launcher.Select = func(name string, lines []string, prompt string) (string, error) {
		return "", nil
	}
	t.Cleanup(func() { launcher.Select = origSelect })

	rc, _, _ := run(t, "switch")
	if rc != 0 || len(*focused) != 0 {
		t.Errorf("rc = %d, focused = %v", rc, *focused)
	}
}

func TestFocus(t *testing.T) {
	focused, _ := stubBackend(t)
	rc, _, _ := run(t, "focus", "0xabc")
	if rc != 0 {
		t.Fatalf("rc = %d", rc)
	}
	if len(*focused) != 1 || (*focused)[0] != "0xabc" {
		t.Errorf("focused = %v", *focused)
	}
}

func TestBackendErrorExits1(t *testing.T) {
	orig := openBackend
	t.Cleanup(func() { openBackend = orig })

	openBackend = func(string) (backend.Backend, error) {
		return fakeBackend{windowsErr: errors.New("boom")}, nil
	}
	if rc, _, stderr := run(t, "list"); rc != 1 || !strings.Contains(stderr, "boom") {
		t.Errorf("windows error: rc = %d, stderr = %q", rc, stderr)
	}

	openBackend = func(string) (backend.Backend, error) { return nil, errors.New("no compositor") }
	if rc, _, stderr := run(t, "focus", "0x1"); rc != 1 || !strings.Contains(stderr, "no compositor") {
		t.Errorf("open error: rc = %d, stderr = %q", rc, stderr)
	}
}

func TestBackendSelection(t *testing.T) {
	_, opened := stubBackend(t)
	origSelect := launcher.Select
	launcher.Select = func(string, []string, string) (string, error) { return "", nil }
	t.Cleanup(func() { launcher.Select = origSelect })
	t.Setenv("WREP_BACKEND", "")
	run(t, "list")
	run(t, "list", "--backend", "sway")
	t.Setenv("WREP_BACKEND", "niri")
	run(t, "focus", "7")
	run(t, "switch", "--backend", "hyprland")
	want := []string{"auto", "sway", "niri", "hyprland"}
	if strings.Join(*opened, ",") != strings.Join(want, ",") {
		t.Errorf("opened = %v, want %v", *opened, want)
	}
}

func TestUnknownCommand(t *testing.T) {
	rc, _, _ := run(t, "bogus")
	if rc != 2 {
		t.Errorf("rc = %d, want 2", rc)
	}
}

func TestNoArgs(t *testing.T) {
	rc, _, _ := run(t)
	if rc != 2 {
		t.Errorf("rc = %d, want 2", rc)
	}
}
