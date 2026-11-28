// Package niri lists and focuses windows through niri msg.
package niri

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"

	"wrep/internal/window"
)

// RunMsg runs `niri msg <args...>` and returns its stdout; tests stub it.
// On a non-zero exit the detail is stderr when non-empty, otherwise stdout.
var RunMsg = func(args ...string) ([]byte, error) {
	argv := append([]string{"msg"}, args...)
	cmd := exec.Command("niri", argv...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = strings.TrimSpace(stdout.String())
		}
		return nil, fmt.Errorf("niri msg %s failed: %s", strings.Join(args, " "), detail)
	}
	return stdout.Bytes(), nil
}

// niriWindow is one entry of `niri msg --json windows`.
type niriWindow struct {
	ID          int64   `json:"id"`
	Title       *string `json:"title"`
	AppID       *string `json:"app_id"`
	WorkspaceID *int64  `json:"workspace_id"`
}

// niriWorkspace is one entry of `niri msg --json workspaces`.
type niriWorkspace struct {
	ID   int64   `json:"id"`
	Idx  int64   `json:"idx"`
	Name *string `json:"name"`
}

// Backend talks to the running niri instance.
type Backend struct{}

// Windows returns all windows reported by `niri msg --json windows`, in the
// reported order. The workspace display name comes from `niri msg --json
// workspaces`: the workspace name, or its idx when the name is null or
// empty. niri has no hidden windows, so Hidden is always false.
func (Backend) Windows() ([]window.Window, error) {
	winOut, err := RunMsg("--json", "windows")
	if err != nil {
		return nil, err
	}
	wsOut, err := RunMsg("--json", "workspaces")
	if err != nil {
		return nil, err
	}
	var wins []niriWindow
	if err := json.Unmarshal(winOut, &wins); err != nil {
		return nil, fmt.Errorf("cannot parse niri msg windows output: %v", err)
	}
	var workspaces []niriWorkspace
	if err := json.Unmarshal(wsOut, &workspaces); err != nil {
		return nil, fmt.Errorf("cannot parse niri msg workspaces output: %v", err)
	}
	names := make(map[int64]string, len(workspaces))
	for _, ws := range workspaces {
		name := ""
		if ws.Name != nil {
			name = *ws.Name
		}
		if name == "" {
			name = strconv.FormatInt(ws.Idx, 10)
		}
		names[ws.ID] = name
	}
	windows := make([]window.Window, 0, len(wins))
	for _, w := range wins {
		out := window.Window{
			ID: strconv.FormatInt(w.ID, 10),
		}
		if w.Title != nil {
			out.Title = *w.Title
		}
		if w.AppID != nil {
			out.AppID = *w.AppID
		}
		if w.WorkspaceID != nil {
			out.Workspace = names[*w.WorkspaceID]
		}
		windows = append(windows, out)
	}
	return windows, nil
}

// idRe guards against command injection: only decimal digits are accepted.
var idRe = regexp.MustCompile(`^[0-9]+$`)

// Focus focuses the window with the given id (the decimal window id from
// `niri msg --json windows`).
func (Backend) Focus(id string) error {
	if !idRe.MatchString(id) {
		return fmt.Errorf("invalid window id: %q", id)
	}
	_, err := RunMsg("action", "focus-window", "--id", id)
	return err
}
