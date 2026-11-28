package wlr

import (
	"bufio"
	"encoding/binary"
	"errors"
	"fmt"
	"io"
)

// conn speaks the Wayland wire format: each message is a header of
// (object id, size<<16 | opcode) followed by 32-bit aligned arguments, all
// in host byte order. Only the argument types this backend needs exist.
type conn struct {
	w      io.Writer
	r      *bufio.Reader
	nextID uint32
}

func newConn(rw io.ReadWriter) *conn {
	// Object id 1 is wl_display; client-allocated ids continue from 2.
	return &conn{w: rw, r: bufio.NewReader(rw), nextID: 2}
}

func (c *conn) newID() uint32 {
	id := c.nextID
	c.nextID++
	return id
}

// send writes one message. Arguments must be uint32 (uint, object, new_id),
// string, or []byte (array).
func (c *conn) send(obj uint32, opcode uint16, args ...any) error {
	var body []byte
	for _, a := range args {
		switch v := a.(type) {
		case uint32:
			body = binary.NativeEndian.AppendUint32(body, v)
		case string:
			body = appendBlob(body, append([]byte(v), 0))
		case []byte:
			body = appendBlob(body, v)
		default:
			panic(fmt.Sprintf("wlr: unsupported argument type %T", a))
		}
	}
	msg := binary.NativeEndian.AppendUint32(nil, obj)
	msg = binary.NativeEndian.AppendUint32(msg, uint32(8+len(body))<<16|uint32(opcode))
	_, err := c.w.Write(append(msg, body...))
	return err
}

func appendBlob(body, blob []byte) []byte {
	body = binary.NativeEndian.AppendUint32(body, uint32(len(blob)))
	body = append(body, blob...)
	for len(body)%4 != 0 {
		body = append(body, 0)
	}
	return body
}

type message struct {
	obj    uint32
	opcode uint16
	args   args
}

func (c *conn) read() (message, error) {
	var hdr [8]byte
	if _, err := io.ReadFull(c.r, hdr[:]); err != nil {
		return message{}, err
	}
	obj := binary.NativeEndian.Uint32(hdr[0:])
	word := binary.NativeEndian.Uint32(hdr[4:])
	size := int(word >> 16)
	if size < 8 {
		return message{}, fmt.Errorf("wayland: bad message size %d", size)
	}
	body := make([]byte, size-8)
	if _, err := io.ReadFull(c.r, body); err != nil {
		return message{}, err
	}
	return message{obj: obj, opcode: uint16(word), args: args{b: body}}, nil
}

var errShortMessage = errors.New("wayland: message shorter than its arguments")

// args decodes event arguments in order. The first decoding error sticks
// and is reported by err; later calls return zero values.
type args struct {
	b   []byte
	err error
}

func (a *args) uint() uint32 {
	if a.err != nil || len(a.b) < 4 {
		a.fail()
		return 0
	}
	v := binary.NativeEndian.Uint32(a.b)
	a.b = a.b[4:]
	return v
}

// bytes reads a length-prefixed, 4-byte padded blob (string or array).
func (a *args) bytes() []byte {
	n := int(a.uint())
	padded := (n + 3) &^ 3
	if a.err != nil || len(a.b) < padded {
		a.fail()
		return nil
	}
	v := a.b[:n]
	a.b = a.b[padded:]
	return v
}

// string decodes a string argument; a null string decodes as "".
func (a *args) string() string {
	b := a.bytes()
	if len(b) == 0 {
		return ""
	}
	return string(b[:len(b)-1])
}

func (a *args) fail() {
	if a.err == nil {
		a.err = errShortMessage
	}
}
