package wcc

import (
	"bytes"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
)

// readIDs reads a List<u32> of at most limit entries.
func readIDs(r *ddl.Reader, limit uint32) []uint32 {
	n := r.U32()
	if n > limit {
		r.Fail()
		return nil
	}
	ids := make([]uint32, 0, n)
	for range n {
		ids = append(ids, r.U32())
	}
	return ids
}

// readAny reads an AnyDataHolder with WCC's 64-character type-name bound and
// detaches the body, which the registry later rewrites in place.
func readAny(r *ddl.Reader, limit int) ddl.AnyData {
	kind := r.String(64)
	payload := r.Buffer(limit)
	return ddl.AnyData{Type: kind, Payload: bytes.Clone(payload)}
}
