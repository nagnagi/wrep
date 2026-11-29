// Package window models compositor windows and the switcher line format.
package window

import (
	"fmt"
	"strings"
)

// Window is one toplevel as reported by a compositor backend.
type Window struct {
	// ID is the backend-specific identifier passed back to Focus.
	ID    string `json:"id"`
	Title string `json:"title"`
	// AppID is the Wayland app_id (the window class under Hyprland/XWayland).
	AppID string `json:"app_id"`
	// Workspace is the display name of the window's workspace, or "" when the
	// backend has no notion of workspaces.
	Workspace string `json:"workspace,omitempty"`
	// Hidden marks windows a switcher should skip by default: special
	// workspaces, scratchpads, minimized or inactive grouped windows.
	Hidden bool `json:"hidden"`
}

// FilterListable returns the windows to show. Without includeAll, hidden
// windows and windows with an empty title are dropped.
func FilterListable(windows []Window, includeAll bool) []Window {
	out := make([]Window, 0, len(windows))
	for _, w := range windows {
		if includeAll || (!w.Hidden && w.Title != "") {
			out = append(out, w)
		}
	}
	return out
}

// Format selects which fields appear in a launcher line.
type Format string

const (
	FormatShort Format = "short" // "<ws> <title>"
	FormatFull  Format = "full"  // "<ws>  <title> - <app_id>"
)

// FormatLine renders one line per window for launchers:
//
//	<display>\t<id>[\0icon\x1f<icon-name>]
//
// The workspace name is right-aligned in 2 columns and omitted when the
// backend reports none. The ID is the last tab-separated field so launchers
// that return the whole selected line (wofi/dmenu) still yield it via
// IDFromLine; fuzzel hides it with --with-nth=1 and returns only it with
// --accept-nth=2. A non-empty icon is appended as rofi-style metadata
// "\0icon\x1f<name>", understood by fuzzel and rofi.
func FormatLine(w Window, format Format, icon string) string {
	text := w.Title
	if format == FormatFull {
		text = fmt.Sprintf("%s - %s", w.Title, w.AppID)
	}
	if w.Workspace != "" {
		sep := " "
		if format == FormatFull {
			sep = "  "
		}
		text = fmt.Sprintf("%2s%s%s", w.Workspace, sep, text)
	}
	line := text + "\t" + w.ID
	if icon != "" {
		line += "\x00icon\x1f" + icon
	}
	return line
}

// IDFromLine extracts the window ID from a selected launcher line.
// Rofi-style metadata ("\0icon\x1f...") is stripped first.
func IDFromLine(line string) string {
	line = strings.TrimRight(line, "\n")
	if i := strings.IndexByte(line, 0); i >= 0 {
		line = line[:i]
	}
	if i := strings.LastIndex(line, "\t"); i >= 0 {
		return strings.TrimSpace(line[i+1:])
	}
	return strings.TrimSpace(line)
}
