// Package wlr lists and focuses windows through the
// wlr-foreign-toplevel-management Wayland protocol, which most wlroots-based
// compositors (and Hyprland, niri, Wayfire, labwc, river) implement. The
// protocol has no notion of workspaces.
package wlr

import (
	"fmt"
	"io"
	"net"
	"path/filepath"
	"strconv"

	"wrep/internal/window"
)

const (
	managerInterface = "zwlr_foreign_toplevel_manager_v1"
	seatInterface    = "wl_seat"
	managerVersion   = 3

	displayID = 1

	// wl_display
	reqDisplaySync        = 0
	reqDisplayGetRegistry = 1
	evDisplayError        = 0

	// wl_registry
	reqRegistryBind  = 0
	evRegistryGlobal = 0

	// wl_callback
	evCallbackDone = 0

	// zwlr_foreign_toplevel_manager_v1
	evManagerToplevel = 0

	// zwlr_foreign_toplevel_handle_v1
	reqHandleActivate = 4
	evHandleTitle     = 0
	evHandleAppID     = 1
	evHandleState     = 4
	evHandleClosed    = 6
	stateMinimized    = 1
)

type toplevel struct {
	obj          uint32
	title, appID string
	minimized    bool
	closed       bool
}

type global struct {
	name, version uint32
}

// session is one connection with the toplevel list it has received.
// toplevels keeps announcement order and is never compacted, so the
// 1-based index stays a valid window ID for the session's lifetime.
type session struct {
	c         *conn
	registry  uint32
	manager   global
	managerID uint32
	seatName  uint32
	seat      uint32
	toplevels []*toplevel
	byObj     map[uint32]*toplevel
}

func newSession(rw io.ReadWriter) (*session, error) {
	s := &session{c: newConn(rw), byObj: map[uint32]*toplevel{}}
	s.registry = s.c.newID()
	if err := s.c.send(displayID, reqDisplayGetRegistry, s.registry); err != nil {
		return nil, err
	}
	if err := s.roundtrip(); err != nil {
		return nil, err
	}
	if s.manager.name == 0 {
		return nil, fmt.Errorf("compositor does not support %s", managerInterface)
	}
	if s.seatName != 0 {
		s.seat = s.c.newID()
		if err := s.c.send(s.registry, reqRegistryBind, s.seatName, seatInterface, uint32(1), s.seat); err != nil {
			return nil, err
		}
	}
	s.managerID = s.c.newID()
	version := min(s.manager.version, managerVersion)
	if err := s.c.send(s.registry, reqRegistryBind, s.manager.name, managerInterface, version, s.managerID); err != nil {
		return nil, err
	}
	// The compositor announces every existing toplevel in response to the
	// bind; the first roundtrip flushes the announcements and the second the
	// property events of handles created during the first.
	for range 2 {
		if err := s.roundtrip(); err != nil {
			return nil, err
		}
	}
	return s, nil
}

// roundtrip sends wl_display.sync and dispatches events until it is done.
func (s *session) roundtrip() error {
	callback := s.c.newID()
	if err := s.c.send(displayID, reqDisplaySync, callback); err != nil {
		return err
	}
	for {
		m, err := s.c.read()
		if err != nil {
			return fmt.Errorf("wayland: %w", err)
		}
		if m.obj == callback && m.opcode == evCallbackDone {
			return nil
		}
		if err := s.dispatch(m); err != nil {
			return err
		}
	}
}

func (s *session) dispatch(m message) error {
	a := &m.args
	switch {
	case m.obj == displayID && m.opcode == evDisplayError:
		obj, code, msg := a.uint(), a.uint(), a.string()
		return fmt.Errorf("wayland error on object %d (code %d): %s", obj, code, msg)
	case m.obj == s.registry && m.opcode == evRegistryGlobal:
		name, iface, version := a.uint(), a.string(), a.uint()
		switch {
		case iface == managerInterface:
			s.manager = global{name, version}
		case iface == seatInterface && s.seatName == 0:
			s.seatName = name
		}
	case m.obj == s.managerID && m.opcode == evManagerToplevel:
		t := &toplevel{obj: a.uint()}
		s.toplevels = append(s.toplevels, t)
		s.byObj[t.obj] = t
	default:
		t, known := s.byObj[m.obj]
		if !known {
			return nil
		}
		switch m.opcode {
		case evHandleTitle:
			t.title = a.string()
		case evHandleAppID:
			t.appID = a.string()
		case evHandleState:
			states := args{b: a.bytes()}
			t.minimized = false
			for len(states.b) >= 4 {
				if states.uint() == stateMinimized {
					t.minimized = true
				}
			}
		case evHandleClosed:
			t.closed = true
		}
	}
	return a.err
}

func (s *session) windows() []window.Window {
	var out []window.Window
	for i, t := range s.toplevels {
		if t.closed {
			continue
		}
		out = append(out, window.Window{
			ID:     strconv.Itoa(i + 1),
			Title:  t.title,
			AppID:  t.appID,
			Hidden: t.minimized,
		})
	}
	return out
}

func (s *session) activate(n int) error {
	// Catch up on events queued since the list was taken (e.g. while a
	// launcher was open), so a window closed in the meantime is detected.
	if err := s.roundtrip(); err != nil {
		return err
	}
	if n > len(s.toplevels) || s.toplevels[n-1].closed {
		return fmt.Errorf("no window with id %d", n)
	}
	if s.seat == 0 {
		return fmt.Errorf("compositor advertises no %s to activate windows with", seatInterface)
	}
	if err := s.c.send(s.toplevels[n-1].obj, reqHandleActivate, s.seat); err != nil {
		return err
	}
	return s.roundtrip()
}

// Backend keeps one Wayland connection open for the life of the process so
// that a window listed by Windows is focused through the very same handle.
// IDs are 1-based positions in the compositor's announcement order; across
// separate invocations they stay valid only while no window opens or closes.
type Backend struct {
	Getenv func(string) string
	s      *session
}

func (b *Backend) session() (*session, error) {
	if b.s != nil {
		return b.s, nil
	}
	conn, err := net.Dial("unix", socketPath(b.Getenv))
	if err != nil {
		return nil, fmt.Errorf("cannot connect to Wayland display: %w", err)
	}
	s, err := newSession(conn)
	if err != nil {
		conn.Close()
		return nil, err
	}
	b.s = s
	return s, nil
}

// socketPath resolves the compositor socket like libwayland does.
func socketPath(getenv func(string) string) string {
	display := getenv("WAYLAND_DISPLAY")
	if display == "" {
		display = "wayland-0"
	}
	if filepath.IsAbs(display) {
		return display
	}
	return filepath.Join(getenv("XDG_RUNTIME_DIR"), display)
}

// Windows returns the open toplevels; minimized ones are marked Hidden.
func (b *Backend) Windows() ([]window.Window, error) {
	s, err := b.session()
	if err != nil {
		return nil, err
	}
	return s.windows(), nil
}

// Focus activates the toplevel with the given ID on the first seat.
func (b *Backend) Focus(id string) error {
	n, err := strconv.Atoi(id)
	if err != nil || n < 1 {
		return fmt.Errorf("invalid window id: %q", id)
	}
	s, err := b.session()
	if err != nil {
		return err
	}
	return s.activate(n)
}
