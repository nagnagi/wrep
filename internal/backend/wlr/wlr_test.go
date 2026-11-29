package wlr

import (
	"bytes"
	"encoding/binary"
	"net"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"

	"wrep/internal/window"
)

type fakeGlobal struct {
	name    uint32
	iface   string
	version uint32
}

type fakeToplevel struct {
	title, appID string
	states       []uint32
	closed       bool
}

// fakeCompositor serves the subset of the protocol the backend uses over a
// real Unix socket, so tests exercise dialing and the wire format end to end.
type fakeCompositor struct {
	globals   []fakeGlobal
	toplevels []fakeToplevel
	// errorOnBind makes the compositor answer the manager bind with a
	// wl_display.error, as a compositor rejecting the client would.
	errorOnBind bool

	mu        sync.Mutex
	activated [][2]uint32 // {handle, seat}
	seatBound uint32
}

func (f *fakeCompositor) start(t *testing.T) func(string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "wayland-test")
	ln, err := net.Listen("unix", path)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { ln.Close() })
	go func() {
		for {
			nc, err := ln.Accept()
			if err != nil {
				return
			}
			go f.serve(nc)
		}
	}()
	return func(k string) string {
		if k == "WAYLAND_DISPLAY" {
			return path
		}
		return ""
	}
}

func (f *fakeCompositor) serve(nc net.Conn) {
	defer nc.Close()
	c := newConn(nc)
	var registry uint32
	for {
		m, err := c.read()
		if err != nil {
			return
		}
		a := &m.args
		switch {
		case m.obj == displayID && m.opcode == reqDisplayGetRegistry:
			registry = a.uint()
			for _, g := range f.globals {
				c.send(registry, evRegistryGlobal, g.name, g.iface, g.version)
			}
		case m.obj == displayID && m.opcode == reqDisplaySync:
			c.send(a.uint(), evCallbackDone, uint32(0))
		case m.obj == registry && m.opcode == reqRegistryBind:
			_, iface, _, id := a.uint(), a.string(), a.uint(), a.uint()
			switch iface {
			case seatInterface:
				f.mu.Lock()
				f.seatBound = id
				f.mu.Unlock()
				c.send(id, 0, uint32(3)) // wl_seat.capabilities, must be ignored
			case managerInterface:
				if f.errorOnBind {
					c.send(displayID, evDisplayError, id, uint32(1), "go away")
					continue
				}
				for i, tl := range f.toplevels {
					h := 0xff000000 + uint32(i)
					c.send(id, evManagerToplevel, h)
					c.send(h, evHandleTitle, tl.title)
					c.send(h, evHandleAppID, tl.appID)
					var st []byte
					for _, s := range tl.states {
						st = binary.NativeEndian.AppendUint32(st, s)
					}
					c.send(h, evHandleState, st)
					c.send(h, 5) // done
					if tl.closed {
						c.send(h, evHandleClosed)
					}
				}
			}
		case m.opcode == reqHandleActivate:
			f.mu.Lock()
			f.activated = append(f.activated, [2]uint32{m.obj, a.uint()})
			f.mu.Unlock()
		}
	}
}

func standardGlobals() []fakeGlobal {
	return []fakeGlobal{
		{1, "wl_compositor", 6},
		{2, seatInterface, 9},
		{3, managerInterface, 3},
		{4, seatInterface, 9}, // a second seat must not replace the first
	}
}

func TestWindows(t *testing.T) {
	f := &fakeCompositor{
		globals: standardGlobals(),
		toplevels: []fakeToplevel{
			{title: "~ - foot", appID: "foot", states: []uint32{2}},
			{title: "gone", appID: "x", closed: true},
			{title: "Firefox", appID: "firefox", states: []uint32{0, 1}},
			{title: "", appID: ""},
		},
	}
	b := &Backend{Getenv: f.start(t)}
	got, err := b.Windows()
	if err != nil {
		t.Fatal(err)
	}
	want := []window.Window{
		{ID: "1", Title: "~ - foot", AppID: "foot"},
		{ID: "3", Title: "Firefox", AppID: "firefox", Hidden: true},
		{ID: "4"},
	}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("Windows() =\n%+v\nwant\n%+v", got, want)
	}
}

func TestFocusActivatesHandleOnFirstSeat(t *testing.T) {
	f := &fakeCompositor{
		globals:   standardGlobals(),
		toplevels: []fakeToplevel{{title: "a"}, {title: "b"}},
	}
	b := &Backend{Getenv: f.start(t)}
	if _, err := b.Windows(); err != nil {
		t.Fatal(err)
	}
	if err := b.Focus("2"); err != nil {
		t.Fatal(err)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	want := [][2]uint32{{0xff000001, f.seatBound}}
	if f.seatBound == 0 || !reflect.DeepEqual(f.activated, want) {
		t.Errorf("activated = %x, want %x", f.activated, want)
	}
}

func TestFocusErrors(t *testing.T) {
	f := &fakeCompositor{
		globals:   standardGlobals(),
		toplevels: []fakeToplevel{{title: "a"}, {title: "closed", closed: true}},
	}
	getenv := f.start(t)
	for _, c := range []struct{ id, want string }{
		{"0", "invalid window id"},
		{"x", "invalid window id"},
		{"2", "no window with id 2"},
		{"3", "no window with id 3"},
	} {
		err := (&Backend{Getenv: getenv}).Focus(c.id)
		if err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("Focus(%q) = %v, want %q", c.id, err, c.want)
		}
	}
	if len(f.activated) != 0 {
		t.Errorf("activated = %v, want none", f.activated)
	}
}

func TestFocusWithoutSeat(t *testing.T) {
	f := &fakeCompositor{
		globals:   []fakeGlobal{{3, managerInterface, 3}},
		toplevels: []fakeToplevel{{title: "a"}},
	}
	err := (&Backend{Getenv: f.start(t)}).Focus("1")
	if err == nil || !strings.Contains(err.Error(), "no wl_seat") {
		t.Errorf("err = %v", err)
	}
}

func TestUnsupportedCompositor(t *testing.T) {
	f := &fakeCompositor{globals: []fakeGlobal{{1, "wl_compositor", 6}}}
	_, err := (&Backend{Getenv: f.start(t)}).Windows()
	if err == nil || !strings.Contains(err.Error(), "does not support "+managerInterface) {
		t.Errorf("err = %v", err)
	}
}

func TestDisplayError(t *testing.T) {
	f := &fakeCompositor{globals: standardGlobals(), errorOnBind: true}
	_, err := (&Backend{Getenv: f.start(t)}).Windows()
	if err == nil || !strings.Contains(err.Error(), "go away") {
		t.Errorf("err = %v", err)
	}
}

func TestNoDisplay(t *testing.T) {
	getenv := func(k string) string {
		return map[string]string{"XDG_RUNTIME_DIR": t.TempDir(), "WAYLAND_DISPLAY": "nope"}[k]
	}
	if _, err := (&Backend{Getenv: getenv}).Windows(); err == nil || !strings.Contains(err.Error(), "cannot connect") {
		t.Errorf("err = %v", err)
	}
}

func TestSocketPath(t *testing.T) {
	env := func(m map[string]string) func(string) string { return func(k string) string { return m[k] } }
	cases := []struct {
		env  map[string]string
		want string
	}{
		{map[string]string{"XDG_RUNTIME_DIR": "/run/user/1", "WAYLAND_DISPLAY": "wayland-1"}, "/run/user/1/wayland-1"},
		{map[string]string{"XDG_RUNTIME_DIR": "/run/user/1"}, "/run/user/1/wayland-0"},
		{map[string]string{"XDG_RUNTIME_DIR": "/run/user/1", "WAYLAND_DISPLAY": "/tmp/w"}, "/tmp/w"},
	}
	for _, c := range cases {
		if got := socketPath(env(c.env)); got != c.want {
			t.Errorf("socketPath(%v) = %q, want %q", c.env, got, c.want)
		}
	}
}

func TestWireEncoding(t *testing.T) {
	var buf bytes.Buffer
	c := newConn(&buf)
	if err := c.send(7, 3, uint32(42), "abc", "abcd", []byte{1, 2, 3, 4, 5}); err != nil {
		t.Fatal(err)
	}
	u := binary.NativeEndian.AppendUint32
	var want []byte
	want = u(want, 7)
	want = u(want, uint32(8+4+(4+4)+(4+8)+(4+8))<<16|3)
	want = u(want, 42)
	want = append(u(want, 4), 'a', 'b', 'c', 0)
	want = append(u(want, 5), 'a', 'b', 'c', 'd', 0, 0, 0, 0)
	want = append(u(want, 5), 1, 2, 3, 4, 5, 0, 0, 0)
	if !bytes.Equal(buf.Bytes(), want) {
		t.Fatalf("encoded\n%v\nwant\n%v", buf.Bytes(), want)
	}

	m, err := newConn(&buf).read()
	if err != nil {
		t.Fatal(err)
	}
	if m.obj != 7 || m.opcode != 3 {
		t.Errorf("header = %d/%d", m.obj, m.opcode)
	}
	if n, s1, s2, arr := m.args.uint(), m.args.string(), m.args.string(), m.args.bytes(); n != 42 || s1 != "abc" || s2 != "abcd" ||
		!bytes.Equal(arr, []byte{1, 2, 3, 4, 5}) || m.args.err != nil {
		t.Errorf("decoded %d %q %q %v err=%v", n, s1, s2, arr, m.args.err)
	}
	if m.args.uint(); m.args.err == nil {
		t.Error("reading past the end must set err")
	}
}

func TestReadRejectsShortHeader(t *testing.T) {
	msg := binary.NativeEndian.AppendUint32(nil, 1)
	msg = binary.NativeEndian.AppendUint32(msg, 4<<16)
	if _, err := newConn(bytes.NewBuffer(msg)).read(); err == nil {
		t.Error("size < 8 must be rejected")
	}
}
