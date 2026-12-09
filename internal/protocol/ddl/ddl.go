// Package ddl encodes the Quazal Data Definition Language primitives that RMC
// arguments and replies are built from: little-endian integers, bool,
// null-terminated String (u16 length including the terminator), Buffer (u32
// length), AnyDataHolder and the shared Gathering and StationURL types. Every
// read is bounded; concrete title records stay in their game packages.
package ddl

import (
	"bytes"
	"encoding/binary"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
)

// ErrMalformed is the RMC malformed-message error, shared so callers can
// test either package's error with errors.Is.
var ErrMalformed = rmc.ErrMalformed

// Reader reads DDL values. The first failure sticks: later reads return zero
// values and Err reports it.
type Reader struct {
	data []byte
	err  error
}

func NewReader(data []byte) *Reader { return &Reader{data: data} }

func (r *Reader) take(n int) []byte {
	if r.err != nil {
		return nil
	}
	if n < 0 || n > len(r.data) {
		r.err = ErrMalformed
		return nil
	}
	out := r.data[:n]
	r.data = r.data[n:]
	return out
}

// Raw reads n bytes.
func (r *Reader) Raw(n int) []byte { return r.take(n) }

func (r *Reader) U32() uint32 {
	b := r.take(4)
	if b == nil {
		return 0
	}
	return binary.LittleEndian.Uint32(b)
}

func (r *Reader) U16() uint16 {
	b := r.take(2)
	if b == nil {
		return 0
	}
	return binary.LittleEndian.Uint16(b)
}

func (r *Reader) U8() byte {
	b := r.take(1)
	if b == nil {
		return 0
	}
	return b[0]
}

// Bool accepts only 0 and 1.
func (r *Reader) Bool() bool {
	b := r.U8()
	if b > 1 {
		r.err = ErrMalformed
	}
	return b == 1
}

// String reads a String of at most limit characters. A zero length is the
// empty string; otherwise the last byte must be the only NUL.
func (r *Reader) String(limit int) string {
	b := r.take(2)
	if b == nil {
		return ""
	}
	n := int(binary.LittleEndian.Uint16(b))
	if n == 0 {
		return ""
	}
	if n > limit+1 {
		r.err = ErrMalformed
		return ""
	}
	b = r.take(n)
	if b == nil {
		return ""
	}
	if b[n-1] != 0 || bytes.IndexByte(b[:n-1], 0) >= 0 {
		r.err = ErrMalformed
		return ""
	}
	return string(b[:n-1])
}

// Buffer reads a Buffer of at most limit bytes.
func (r *Reader) Buffer(limit int) []byte {
	n := r.U32()
	if r.err != nil {
		return nil
	}
	if uint64(n) > uint64(limit) {
		r.err = ErrMalformed
		return nil
	}
	return r.take(int(n))
}

// Done reports a clean read that consumed every byte.
func (r *Reader) Done() bool     { return r.err == nil && len(r.data) == 0 }
func (r *Reader) Err() error     { return r.err }
func (r *Reader) Remaining() int { return len(r.data) }

// Rest returns the unread bytes without consuming them.
func (r *Reader) Rest() []byte { return r.data }

// Any reads an AnyDataHolder: the type name and the serialized body.
func (r *Reader) Any(limit int) AnyData {
	return AnyData{Type: r.String(128), Payload: r.Buffer(limit)}
}

// Writer writes DDL values, bounded by rmc.MaxMessageSize. The first failure
// sticks and Bytes reports it.
type Writer struct {
	data []byte
	err  error
}

func (w *Writer) Raw(data []byte) {
	if w.err != nil {
		return
	}
	if len(data) > rmc.MaxMessageSize-len(w.data) {
		w.err = ErrMalformed
		return
	}
	w.data = append(w.data, data...)
}

func (w *Writer) U32(v uint32) {
	var b [4]byte
	binary.LittleEndian.PutUint32(b[:], v)
	w.Raw(b[:])
}

func (w *Writer) U16(v uint16) {
	var b [2]byte
	binary.LittleEndian.PutUint16(b[:], v)
	w.Raw(b[:])
}

func (w *Writer) U8(v byte) { w.Raw([]byte{v}) }

func (w *Writer) Bool(v bool) {
	if v {
		w.U8(1)
	} else {
		w.U8(0)
	}
}

// String writes a String; values containing NUL are rejected.
func (w *Writer) String(v string) {
	if len(v) > 65534 || bytes.IndexByte([]byte(v), 0) >= 0 {
		w.err = ErrMalformed
		return
	}
	var b [2]byte
	binary.LittleEndian.PutUint16(b[:], uint16(len(v)+1))
	w.Raw(b[:])
	w.Raw([]byte(v))
	w.Raw([]byte{0})
}

func (w *Writer) Buffer(v []byte) {
	if len(v) > rmc.MaxMessageSize {
		w.err = ErrMalformed
		return
	}
	w.U32(uint32(len(v)))
	w.Raw(v)
}

func (w *Writer) Any(v AnyData) {
	w.String(v.Type)
	w.Buffer(v.Payload)
}

func (w *Writer) Bytes() ([]byte, error) { return w.data, w.err }

// AnyData retains the SDK type name and serialized concrete body. The adapter
// owns any inner Data length and fields; storage preserves the exact bytes.
type AnyData struct {
	Type    string `json:"type"`
	Payload []byte `json:"payload"`
}

// Gathering contains the common Rendez-Vous base fields. Some concrete titles
// wrap their entire Data body with another length; that is outside this codec.
type Gathering struct {
	ID, OwnerPID, HostPID                uint32
	MinParticipants, MaxParticipants     uint16
	Policy, PolicyArgument, Flags, State uint32
	Description                          string
}

func (r *Reader) Gathering() Gathering {
	return Gathering{ID: r.U32(), OwnerPID: r.U32(), HostPID: r.U32(),
		MinParticipants: r.U16(), MaxParticipants: r.U16(), Policy: r.U32(),
		PolicyArgument: r.U32(), Flags: r.U32(), State: r.U32(), Description: r.String(512)}
}

func (w *Writer) Gathering(g Gathering) {
	w.U32(g.ID)
	w.U32(g.OwnerPID)
	w.U32(g.HostPID)
	w.U16(g.MinParticipants)
	w.U16(g.MaxParticipants)
	w.U32(g.Policy)
	w.U32(g.PolicyArgument)
	w.U32(g.Flags)
	w.U32(g.State)
	w.String(g.Description)
}

// Fail marks the read malformed, for title-level validation inside a record.
func (r *Reader) Fail() {
	if r.err == nil {
		r.err = ErrMalformed
	}
}

// Append helpers build replies directly into a byte slice. Unlike Writer they
// do not bound the total size; callers write small, already-bounded values.

func AppendU32(b []byte, v uint32) []byte { return binary.LittleEndian.AppendUint32(b, v) }

func AppendBool(b []byte, v bool) []byte {
	if v {
		return append(b, 1)
	}
	return append(b, 0)
}

// AppendString writes a String; the empty string is a lone terminator (01 00 00).
func AppendString(b []byte, s string) []byte {
	b = binary.LittleEndian.AppendUint16(b, uint16(len(s)+1))
	b = append(b, s...)
	return append(b, 0)
}

func AppendAny(b []byte, data AnyData) []byte {
	b = AppendString(b, data.Type)
	b = AppendU32(b, uint32(len(data.Payload)))
	return append(b, data.Payload...)
}
