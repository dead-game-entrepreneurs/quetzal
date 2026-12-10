package commandos

import (
	"strconv"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
)

// gameModes are the modes the description-prefix builder 0x456080 encodes
// (docs/games/commandos/matchmaking.md).
var gameModes = map[byte]string{0: "Deathmatch", 1: "Team Deathmatch", 3: "Sabotage"}

// stats lists every room as waiting: the host sets state 2 as soon as it
// registers, so no state marks a started match. The free-text name and detail
// arrays are never read. See the Stats section of
// docs/games/commandos/matchmaking.md.
func (s *sessions) stats() game.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	online := map[uint32]bool{}
	for who := range s.peers {
		online[who.PID] = true
	}
	inRooms := map[uint32]bool{}
	var lobbies []game.Lobby
	for id, room := range s.rooms {
		players := map[uint32]bool{}
		for who := range room.members {
			players[who.PID] = true
			if online[who.PID] {
				inRooms[who.PID] = true
			}
		}
		mode, ok := gameModes[room.data.Mode]
		if !ok {
			mode = "mode " + strconv.Itoa(int(room.data.Mode))
		}
		lobbies = append(lobbies, game.Lobby{ID: strconv.FormatUint(uint64(id), 10), Players: len(players),
			MaxPlayers: maxMembers, GameType: mode, Attributes: map[string]any{}})
	}
	return game.Stats{PlayersOnline: len(online), PlayersInLobbies: len(inRooms), Lobbies: lobbies}
}
