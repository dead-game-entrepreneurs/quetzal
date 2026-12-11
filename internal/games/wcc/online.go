package wcc

import (
	"strconv"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
)

// stats lists every gathering as waiting and never reads strPassword
// (docs/games/wcc/analysis.md#stats).
func (s *registry) stats() game.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	// players_online counts live sessions, one per registered connection.
	inRooms := map[connection]bool{}
	var lobbies []game.Lobby
	for id, g := range s.gatherings {
		players := g.memberPIDs()
		for c := range g.members {
			if _, live := s.live[c]; live {
				inRooms[c] = true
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
	return game.Stats{PlayersOnline: len(s.live), PlayersInLobbies: len(inRooms), Lobbies: lobbies}
}
