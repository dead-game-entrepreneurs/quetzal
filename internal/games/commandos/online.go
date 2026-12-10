package commandos

import (
	"strconv"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
)

// gameModes are the modes the description-prefix builder 0x456080 encodes
// (docs/games/commandos/matchmaking.md).
var gameModes = map[byte]string{0: "Deathmatch", 1: "Team Deathmatch", 3: "Sabotage"}

// stats lists every room as waiting (state 2 is set at creation) and never reads
// the free-text arrays; see docs/games/commandos/matchmaking.md#stats.
func (s *sessions) stats() game.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	// players_online counts live sessions, one per registered connection.
	inRooms := map[participant]bool{}
	var lobbies []game.Lobby
	for id, room := range s.rooms {
		players := map[uint32]bool{}
		for who := range room.members {
			players[who.PID] = true
			if _, live := s.peers[who]; live {
				inRooms[who] = true
			}
		}
		mode, ok := gameModes[room.data.Mode]
		if !ok {
			mode = "mode " + strconv.Itoa(int(room.data.Mode))
		}
		lobbies = append(lobbies, game.Lobby{ID: strconv.FormatUint(uint64(id), 10), Players: len(players),
			MaxPlayers: maxMembers, GameType: mode, Attributes: map[string]any{}})
	}
	return game.Stats{PlayersOnline: len(s.peers), PlayersInLobbies: len(inRooms), Lobbies: lobbies}
}
