// Package hyprland lists and focuses windows through hyprctl.
package hyprland

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strings"

	"wrep/internal/window"
)

// RunJSON and RunDispatch are variables so tests can stub hyprctl.

// RunJSON runs `hyprctl <args> -j` and returns its stdout.
var RunJSON = func(args ...string) ([]byte, error) {
	argv := append(append([]string{}, args...), "-j")
	cmd := exec.Command("hyprctl", argv...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("hyprctl %s failed: %s",
			strings.Join(args, " "), strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// RunDispatch runs `hyprctl dispatch <dispatcher> [args...]`.
var RunDispatch = func(dispatcher string, args ...string) error {
	argv := append([]string{"hyprctl", "dispatch", dispatcher}, args...)
	cmd := exec.Command(argv[0], argv[1:]...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("hyprctl dispatch %s failed: %s",
			strings.Join(argv[2:], " "), strings.TrimSpace(stderr.String()))
	}
	return nil
}

// client is one entry of `hyprctl clients -j`.
type client struct {
	Address   string `json:"address"`
	Mapped    bool   `json:"mapped"`
	Hidden    bool   `json:"hidden"`
	Workspace struct {
		Name string `json:"name"`
	} `json:"workspace"`
	Monitor int    `json:"monitor"`
	Class   string `json:"class"`
	Title   string `json:"title"`
}

// Backend talks to the running Hyprland instance.
type Backend struct{}

// Windows returns the mapped clients. Windows on special workspaces
// (monitor -1) and inactive group members are marked Hidden; unmapped
// clients are dropped.
func (Backend) Windows() ([]window.Window, error) {
	out, err := RunJSON("clients")
	if err != nil {
		return nil, err
	}
	if len(bytes.TrimSpace(out)) == 0 {
		return nil, nil
	}
	var clients []client
	if err := json.Unmarshal(out, &clients); err != nil {
		return nil, fmt.Errorf("cannot parse hyprctl clients output: %v", err)
	}
	windows := make([]window.Window, 0, len(clients))
	for _, c := range clients {
		if !c.Mapped {
			continue
		}
		windows = append(windows, window.Window{
			ID:        c.Address,
			Title:     c.Title,
			AppID:     c.Class,
			Workspace: c.Workspace.Name,
			Hidden:    c.Hidden || c.Monitor == -1,
		})
	}
	return windows, nil
}

// addressRe guards against Lua injection: the address is interpolated into
// a Lua string on Hyprland 0.55+, so only 0x-prefixed hex is accepted.
var addressRe = regexp.MustCompile(`^0x[0-9a-fA-F]+$`)

// Focus focuses the window with the given address (e.g. 0x55a1b9c2fb30).
// It first tries the legacy hyprlang form, then falls back to the Lua form
// used by Hyprland 0.55+ (Lua config), where dispatch args are Lua code.
func (Backend) Focus(address string) error {
	if !addressRe.MatchString(address) {
		return fmt.Errorf("invalid window address: %q", address)
	}
	if err := RunDispatch("focuswindow", "address:"+address); err == nil {
		return nil
	}
	lua := fmt.Sprintf(`hl.dsp.focus({ window = %q })`, "address:"+address)
	return RunDispatch(lua)
}
