// Package sway lists and focuses windows through swaymsg.
package sway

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

// RunMsg runs `swaymsg <args...>` and returns its stdout; tests stub it.
// swaymsg reports command failures as JSON on stdout, so on a non-zero exit
// the detail is stderr when non-empty, otherwise the JSON "error" messages
// (or the raw stdout if it is not such JSON).
var RunMsg = func(args ...string) ([]byte, error) {
	cmd := exec.Command("swaymsg", args...)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		detail := strings.TrimSpace(stderr.String())
		if detail == "" {
			detail = commandError(stdout.Bytes())
		}
		return nil, fmt.Errorf("swaymsg %s failed: %s", strings.Join(args, " "), detail)
	}
	return stdout.Bytes(), nil
}

// commandError extracts the messages from a failed command reply such as
// [{"success": false, "error": "No matching node."}].
func commandError(out []byte) string {
	var replies []struct {
		Error string `json:"error"`
	}
	var msgs []string
	if json.Unmarshal(out, &replies) == nil {
		for _, r := range replies {
			if r.Error != "" {
				msgs = append(msgs, r.Error)
			}
		}
	}
	if len(msgs) == 0 {
		return strings.TrimSpace(string(out))
	}
	return strings.Join(msgs, "; ")
}

// node is one node of `swaymsg -t get_tree`.
type node struct {
	ID            int64        `json:"id"`
	Type          string       `json:"type"`
	Name          *string      `json:"name"`
	AppID         *string      `json:"app_id"`
	WindowProps   *windowProps `json:"window_properties"`
	Nodes         []*node      `json:"nodes"`
	FloatingNodes []*node      `json:"floating_nodes"`
}

// windowProps holds the XWayland window properties; such windows have a
// null app_id and are identified by their class.
type windowProps struct {
	Class string `json:"class"`
}

// scratchpadWorkspace is the name of the workspace holding scratchpad
// windows; windows under it are hidden from the default list.
const scratchpadWorkspace = "__i3_scratch"

// Backend talks to the running sway instance.
type Backend struct{}

// Windows returns all windows in the tree returned by `swaymsg -t
// get_tree`, in depth-first order (nodes before floating_nodes).
// Windows on the scratchpad are marked Hidden.
func (Backend) Windows() ([]window.Window, error) {
	out, err := RunMsg("-t", "get_tree")
	if err != nil {
		return nil, err
	}
	var root node
	if err := json.Unmarshal(out, &root); err != nil {
		return nil, fmt.Errorf("cannot parse swaymsg get_tree output: %v", err)
	}
	var windows []window.Window
	walk(&root, "", false, &windows)
	return windows, nil
}

// walk appends the windows found under n to out. workspace is the name of
// the nearest ancestor workspace (scratchpad counts as hidden).
func walk(n *node, workspace string, hidden bool, out *[]window.Window) {
	if n.Type == "workspace" && n.Name != nil {
		if *n.Name == scratchpadWorkspace {
			workspace, hidden = "", true
		} else {
			workspace, hidden = *n.Name, false
		}
	}
	if isWindow(n) {
		w := window.Window{
			ID:        strconv.FormatInt(n.ID, 10),
			Workspace: workspace,
			Hidden:    hidden,
		}
		if n.Name != nil {
			w.Title = *n.Name
		}
		switch {
		case n.AppID != nil:
			w.AppID = *n.AppID
		case n.WindowProps != nil:
			w.AppID = n.WindowProps.Class
		}
		*out = append(*out, w)
	}
	for _, child := range n.Nodes {
		walk(child, workspace, hidden, out)
	}
	for _, child := range n.FloatingNodes {
		walk(child, workspace, hidden, out)
	}
}

// isWindow reports whether n is a window: a con or floating_con with an
// app_id, or an XWayland window (null app_id, window_properties present).
// Split containers are not windows but their children are still walked.
func isWindow(n *node) bool {
	if n.Type != "con" && n.Type != "floating_con" {
		return false
	}
	return n.AppID != nil || n.WindowProps != nil
}

// idRe guards against command injection: the id is interpolated into a
// sway criteria string, so only decimal digits are accepted.
var idRe = regexp.MustCompile(`^[0-9]+$`)

// Focus focuses the window with the given con_id (the decimal node id
// from the get_tree output).
func (Backend) Focus(id string) error {
	if !idRe.MatchString(id) {
		return fmt.Errorf("invalid window id: %q", id)
	}
	_, err := RunMsg("[con_id=" + id + "] focus")
	return err
}
