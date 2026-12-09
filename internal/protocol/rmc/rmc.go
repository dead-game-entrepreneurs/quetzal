// Package rmc frames Quazal Remote Method Calls: the length-prefixed request
// and response records carried in PRUDP DATA payloads, and their result codes.
// Argument bodies are DDL-encoded (see internal/protocol/ddl).
package rmc

import (
	"bytes"
	"encoding/binary"
	"errors"
)

const (
	MaxMessageSize        = 64 * 1024
	Success        uint32 = 0x00010001
	GenericFailure uint32 = 0x80010002
)

// ErrMalformed rejects a malformed RMC record or DDL body.
var ErrMalformed = errors.New("quazal: malformed RPC message")

// Request includes the four-byte Message length prefix, as emitted by 0x21aa80.
type Request struct {
	Protocol       byte
	CallID, Method uint32
	Args           []byte
}
type Response struct {
	Protocol                  byte
	Success                   bool
	CallID, Method, ErrorCode uint32
	Payload                   []byte
}

func validRecord(wire []byte) bool {
	return len(wire) >= 4 && len(wire) <= MaxMessageSize && uint64(binary.LittleEndian.Uint32(wire)) == uint64(len(wire)-4)
}
func ParseRequest(wire []byte) (Request, error) {
	if !validRecord(wire) || len(wire) < 13 || wire[4]&0x80 == 0 {
		return Request{}, ErrMalformed
	}
	method := binary.LittleEndian.Uint32(wire[9:])
	if method == 0 || method >= 0x8000 {
		return Request{}, ErrMalformed
	}
	return Request{Protocol: wire[4] & 0x7f, CallID: binary.LittleEndian.Uint32(wire[5:]), Method: method, Args: bytes.Clone(wire[13:])}, nil
}
func EncodeRequest(r Request) ([]byte, error) {
	if r.Protocol > 127 || r.Method == 0 || r.Method >= 0x8000 || len(r.Args) > MaxMessageSize-13 {
		return nil, ErrMalformed
	}
	wire := make([]byte, 13+len(r.Args))
	binary.LittleEndian.PutUint32(wire, uint32(len(wire)-4))
	wire[4] = r.Protocol | 0x80
	binary.LittleEndian.PutUint32(wire[5:], r.CallID)
	binary.LittleEndian.PutUint32(wire[9:], r.Method)
	copy(wire[13:], r.Args)
	return wire, nil
}
func SuccessReply(r Request, payload []byte) ([]byte, error) {
	if len(payload) > MaxMessageSize-14 {
		return nil, ErrMalformed
	}
	wire := make([]byte, 14+len(payload))
	binary.LittleEndian.PutUint32(wire, uint32(len(wire)-4))
	wire[4] = r.Protocol
	wire[5] = 1
	binary.LittleEndian.PutUint32(wire[6:], r.CallID)
	binary.LittleEndian.PutUint32(wire[10:], r.Method|0x8000)
	copy(wire[14:], payload)
	return wire, nil
}
func ErrorReply(r Request, code uint32) []byte {
	wire := make([]byte, 14)
	binary.LittleEndian.PutUint32(wire, 10)
	wire[4] = r.Protocol
	binary.LittleEndian.PutUint32(wire[6:], code|0x80000000)
	binary.LittleEndian.PutUint32(wire[10:], r.CallID)
	return wire
}
func ParseResponse(wire []byte) (Response, error) {
	if !validRecord(wire) || len(wire) < 10 || wire[4]&0x80 != 0 || wire[5] > 1 {
		return Response{}, ErrMalformed
	}
	r := Response{Protocol: wire[4], Success: wire[5] == 1}
	if !r.Success {
		if len(wire) != 14 {
			return Response{}, ErrMalformed
		}
		r.ErrorCode = binary.LittleEndian.Uint32(wire[6:])
		r.CallID = binary.LittleEndian.Uint32(wire[10:])
		return r, nil
	}
	if len(wire) < 14 {
		return Response{}, ErrMalformed
	}
	r.CallID = binary.LittleEndian.Uint32(wire[6:])
	method := binary.LittleEndian.Uint32(wire[10:])
	if method&0x8000 == 0 {
		return Response{}, ErrMalformed
	}
	r.Method = method &^ 0x8000
	r.Payload = bytes.Clone(wire[14:])
	return r, nil
}
