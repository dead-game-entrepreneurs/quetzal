package rsvpsp

import (
	"encoding/binary"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
)

// putString writes a String the way the Spark client's records expect: the
// empty string is a zero length with no terminator (00 00), unlike the SDK's
// usual lone terminator (ddl.AppendString writes 01 00 00).
func putString(b []byte, v string) []byte {
	if v == "" {
		return append(b, 0, 0)
	}
	b = binary.LittleEndian.AppendUint16(b, uint16(len(v)+1))
	return append(append(b, v...), 0)
}

// sparkAny writes an AnyDataHolder whose type name uses putString.
func sparkAny(b []byte, data ddl.AnyData) []byte {
	b = putString(b, data.Type)
	b = ddl.AppendU32(b, uint32(len(data.Payload)))
	return append(b, data.Payload...)
}
