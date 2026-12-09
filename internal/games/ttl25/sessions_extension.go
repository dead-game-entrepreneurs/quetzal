package ttl25

import (
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"

	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
)

// MatchMakingProtocolExt (50), dispatcher 0x540908, has four methods.
func (s *sessionRegistry) extension(peer prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
	r := ddl.NewReader(request.Args)
	if request.Method < 1 || request.Method > 4 {
		return nil, service.Unsupported("unsupported matchmaking extension method")
	}
	if request.Method == 4 {
		return s.gatheringURLs(peer, pid, request.Args)
	}
	gid := r.U32()
	if request.Method == 1 {
		r.String(512)
	} else {
		r.Bool()
	}
	if !r.Done() {
		return nil, ddl.ErrMalformed
	}
	owner := ownerOf(peer, pid)
	s.mu.Lock()
	s.pruneMigrations()
	room, exists := s.rooms[gid]
	if request.Method == 1 {
		defer s.mu.Unlock()
		if !exists {
			s.pruneFinished()
			if round, ok := s.finished[gid]; ok {
				return ddl.AppendBool(nil, round.room.reporters[owner]), nil
			}
			return ddl.AppendBool(nil, false), nil
		}
		return ddl.AppendBool(nil, s.leaveRoom(owner, gid, room, "participation ended")), nil
	}
	accessible := exists && (room.fields["isPrivate"] != "1" || room.owner == owner || roomMember(room, pid))
	s.mu.Unlock()
	if !accessible {
		return ddl.AppendU32(nil, 0), nil
	}
	// All retained members are live registered connections. The SDK's bool
	// filter cannot introduce offline records in this in-memory registry.
	method := uint32(13)
	if request.Method == 3 {
		method = 15
	}
	return s.lobby(peer, pid, rmc.Request{Method: method, Args: ddl.AppendU32(nil, gid)})
}

func (s *sessionRegistry) gatheringURLs(peer prudp.Peer, pid uint32, args []byte) ([]byte, error) {
	r := ddl.NewReader(args)
	ids := readIDs(r, 32)
	if !r.Done() {
		return nil, ddl.ErrMalformed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneMigrations()
	owner := ownerOf(peer, pid)
	seen := map[uint32]bool{}
	var records [][]byte
	for _, gid := range ids {
		room, exists := s.rooms[gid]
		if seen[gid] || !exists || room.fields["isPrivate"] == "1" && room.owner != owner && !roomMember(room, pid) {
			continue
		}
		seen[gid] = true
		urls := s.participantURLsFor(owner, gid, room)
		b := ddl.AppendU32(nil, gid)
		b = ddl.AppendU32(b, uint32(len(urls)))
		for _, url := range urls {
			b = ddl.AppendString(b, url)
		}
		records = append(records, b)
	}
	b := ddl.AppendU32(nil, uint32(len(records)))
	for _, record := range records {
		b = append(b, record...)
	}
	return b, nil
}
