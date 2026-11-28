package backend

import (
	"fmt"
	"strings"
	"testing"

	"wrep/internal/backend/hyprland"
	"wrep/internal/backend/wlr"
)

func env(vars map[string]string) func(string) string {
	return func(k string) string { return vars[k] }
}

func TestOpenAutoDetectsHyprland(t *testing.T) {
	for _, name := range []string{"", Auto} {
		b, err := Open(name, env(map[string]string{"HYPRLAND_INSTANCE_SIGNATURE": "x", "WAYLAND_DISPLAY": "wayland-1"}))
		if err != nil {
			t.Fatal(err)
		}
		if _, ok := b.(hyprland.Backend); !ok {
			t.Errorf("Open(%q) = %T, want hyprland.Backend", name, b)
		}
	}
}

func TestOpenAutoDetectsCompositorIPC(t *testing.T) {
	for _, c := range []struct {
		env  string
		want string
	}{{"SWAYSOCK", "sway.Backend"}, {"NIRI_SOCKET", "niri.Backend"}} {
		b, err := Open(Auto, env(map[string]string{c.env: "/run/x.sock", "WAYLAND_DISPLAY": "wayland-1"}))
		if err != nil {
			t.Fatal(err)
		}
		if got := fmt.Sprintf("%T", b); got != c.want {
			t.Errorf("%s set: Open = %s, want %s", c.env, got, c.want)
		}
	}
}

func TestOpenAutoFallsBackToWlr(t *testing.T) {
	b, err := Open(Auto, env(map[string]string{"WAYLAND_DISPLAY": "wayland-1"}))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := b.(*wlr.Backend); !ok {
		t.Errorf("Open = %T, want *wlr.Backend", b)
	}
}

func TestOpenAutoNothingDetected(t *testing.T) {
	_, err := Open(Auto, env(nil))
	if err == nil || !strings.Contains(err.Error(), "no supported compositor") {
		t.Errorf("err = %v", err)
	}
}

func TestOpenByName(t *testing.T) {
	if _, err := Open("hyprland", env(nil)); err != nil {
		t.Errorf("explicit hyprland: %v", err)
	}
	if _, err := Open("bogus", env(nil)); err == nil || !strings.Contains(err.Error(), "unknown backend") {
		t.Errorf("bogus: err = %v", err)
	}
}
