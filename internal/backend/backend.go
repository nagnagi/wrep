// Package backend selects the compositor backend that lists and focuses
// windows.
package backend

import (
	"fmt"
	"strings"

	"wrep/internal/backend/hyprland"
	"wrep/internal/backend/niri"
	"wrep/internal/backend/sway"
	"wrep/internal/backend/wlr"
	"wrep/internal/window"
)

// Backend lists the compositor's windows and focuses one by Window.ID.
type Backend interface {
	Windows() ([]window.Window, error)
	Focus(id string) error
}

// Auto selects the backend from the session environment.
const Auto = "auto"

type entry struct {
	name string
	// env is the variable whose presence identifies the running compositor.
	env  string
	open func(getenv func(string) string) Backend
}

// registry is ordered by detection priority: compositor-specific IPC first
// (it knows workspaces), generic Wayland protocols last.
var registry = []entry{
	{"hyprland", "HYPRLAND_INSTANCE_SIGNATURE", func(func(string) string) Backend { return hyprland.Backend{} }},
	{"sway", "SWAYSOCK", func(func(string) string) Backend { return sway.Backend{} }},
	{"niri", "NIRI_SOCKET", func(func(string) string) Backend { return niri.Backend{} }},
	{"wlr", "WAYLAND_DISPLAY", func(getenv func(string) string) Backend { return &wlr.Backend{Getenv: getenv} }},
}

// Names returns the selectable backend names, "auto" first.
func Names() []string {
	names := []string{Auto}
	for _, e := range registry {
		names = append(names, e.name)
	}
	return names
}

// Open returns the backend called name. For "" or "auto" the first backend
// whose environment variable is set in getenv is chosen.
func Open(name string, getenv func(string) string) (Backend, error) {
	if name == "" || name == Auto {
		for _, e := range registry {
			if getenv(e.env) != "" {
				return e.open(getenv), nil
			}
		}
		return nil, fmt.Errorf("no supported compositor detected (set --backend; available: %s)",
			strings.Join(Names()[1:], ", "))
	}
	for _, e := range registry {
		if e.name == name {
			return e.open(getenv), nil
		}
	}
	return nil, fmt.Errorf("unknown backend: %s (available: %s)", name, strings.Join(Names(), ", "))
}
