package wcc

import (
	"strconv"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
)

// stats lists every gathering as a waiting table: no state value or tail flag
// is established as "game started". The Stats section of
// docs/games/wcc/analysis.md lists the fields; strPassword is never read.
func (s *registry) stats() game.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	online := map[uint32]bool{}
	for c := range s.live {
		online[c.pid] = true
	}
	inRooms := map[uint32]bool{}
	var lobbies []game.Lobby
	for id, g := range s.gatherings {
		players := g.memberPIDs()
		for _, pid := range players {
			if online[pid] {
				inRooms[pid] = true
			}
		}
		lobby := game.Lobby{ID: strconv.FormatUint(uint64(id), 10), Players: len(players), MaxPlayers: capacity(g),
			Attributes: map[string]any{"gathering_class": g.data.Type}}
		r := ddl.NewReader(g.data.Payload[offsetDescription:])
		r.String(256)
		if tail := r.Rest(); r.Err() == nil && len(tail) == cardTableTail && g.data.Type != "ChatGathering" {
			lobby.GameType = "game rules " + strconv.Itoa(int(int8(tail[0])))
			lobby.Attributes["eye_toy_only"] = tail[1] != 0
			lobby.Attributes["timeout"] = int(int8(tail[3]))
			lobby.Attributes["private"] = tail[4] != 0
			lobby.Attributes["rating"] = int(int8(tail[5]))
			lobby.Attributes["tournament"] = tail[8] != 0
		}
		lobbies = append(lobbies, lobby)
	}
	return game.Stats{PlayersOnline: len(online), PlayersInLobbies: len(inRooms), Lobbies: lobbies}
}
