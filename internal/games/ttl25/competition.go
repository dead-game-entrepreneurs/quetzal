package ttl25

import (
	"strconv"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
)

// Competition 26/2 registers a round with its ranking. The retail round-create
// path calls writer 0x534d78 with Ranking 1 and the new TTLRound's gathering ID.
func (s *sessionRegistry) registerCompetitionRound(peer prudp.Peer, pid uint32, args []byte) ([]byte, error) {
	r := ddl.NewReader(args)
	competition, gid := r.U32(), r.U32()
	if !r.Done() {
		return nil, ddl.ErrMalformed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	room, exists := s.rooms[gid]
	// The competition association is supplied by this RPC, separately from
	// TTLRound's initial fields. Retail creates the round with a zero trailing
	// value before calling 26/2 with the selected Ranking ID.
	if !exists || room.owner != ownerOf(peer, pid) || room.data.Type != "TTLRound" || competition != 1 {
		return ddl.AppendBool(nil, false), nil
	}
	room.fields["competition"] = strconv.FormatUint(uint64(competition), 10)
	// Capture the host staging room's ranked setting before either room exits.
	// A competition association alone must not turn an unranked match into one.
	room.fields["rated"] = "0"
	for _, staging := range s.rooms {
		if staging.data.Type == "TTLSession" && staging.owner == room.owner && staging.fields["isRanked"] == "1" {
			room.fields["rated"] = "1"
		}
	}
	s.rooms[gid] = room
	return ddl.AppendBool(nil, true), nil
}
