package snowblind

import (
	"strconv"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
)

// roundActive is the state round creation 0x2314b0 sets once the native
// session launches (docs/games/snowblind/protocols.md).
const roundActive = 2

// setState records a room's gathering state and when a round became active.
func (r *room) setState(state uint32) {
	if r.data.Kind == "Gathering" && state == roundActive && r.data.State != roundActive {
		r.playingSince = time.Now()
	} else if state != roundActive {
		r.playingSince = time.Time{}
	}
	r.data.State = state
}

// snapshot lists each BO3Match lobby, playing while one of its rounds is
// active. The Stats section of docs/games/snowblind/protocols.md lists the
// fields.
func (s *sessions) snapshot() game.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	online := map[uint32]bool{}
	for who := range s.peers {
		online[who.pid] = true
	}
	inRooms := map[uint32]bool{}
	var lobbies []game.Lobby
	for id, r := range s.rooms {
		players := map[uint32]bool{}
		for who := range r.members {
			players[who.pid] = true
			if online[who.pid] {
				inRooms[who.pid] = true
			}
		}
		if r.data.Kind != "BO3Match" {
			continue
		}
		lobby := game.Lobby{ID: strconv.FormatUint(uint64(id), 10), Players: len(players), MaxPlayers: int(r.capacity),
			GameType: "game type " + strconv.Itoa(int(r.data.Mode)), Map: "map " + strconv.FormatUint(uint64(r.data.Map), 10),
			Attributes: map[string]any{"mods": int(r.data.Mods), "ranked": false}}
		for _, round := range s.rooms {
			if round.parent != id || round.data.Kind != "Gathering" {
				continue
			}
			if round.competition == 1 {
				lobby.Attributes["ranked"] = true
			}
			if round.data.State == roundActive && (!lobby.Playing || round.playingSince.Before(lobby.StartedAt)) {
				lobby.Playing, lobby.StartedAt = true, round.playingSince
			}
		}
		lobbies = append(lobbies, lobby)
	}
	return game.Stats{PlayersOnline: len(online), PlayersInLobbies: len(inRooms), Lobbies: lobbies}
}
