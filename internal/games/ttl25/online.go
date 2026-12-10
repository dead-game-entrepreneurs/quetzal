package ttl25

import (
	"strconv"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
)

// roundActive is the state a TTLRound enters when play starts
// (docs/games/25tolife/connectivity.md).
const roundActive = 2

// setState records a room's gathering state and when a round became active.
func (s *sessionRegistry) setState(room *sessionRecord, state uint32) {
	if room.data.Type == "TTLRound" && state == roundActive && room.state != roundActive {
		room.playingSince = s.now()
	} else if state != roundActive {
		room.playingSince = time.Time{}
	}
	room.state = state
}

// stats lists staging rooms, playing while the host's round is active, and any
// round without one (docs/games/25tolife/analysis.md#stats).
func (s *sessionRegistry) stats() game.Stats {
	s.mu.Lock()
	defer s.mu.Unlock()
	// A round belongs to its host's staging room, as in competition.go.
	staging := map[sessionOwner]bool{}
	active := map[sessionOwner]sessionRecord{}
	for _, room := range s.rooms {
		switch {
		case room.owner.pid == 0:
		case room.data.Type == "TTLSession":
			staging[room.owner] = true
		case room.state == roundActive:
			active[room.owner] = room
		}
	}
	// players_online counts live sessions, one per registered connection.
	inRooms := map[sessionOwner]bool{}
	var lobbies []game.Lobby
	for id, room := range s.rooms {
		for who := range room.members {
			if _, live := s.peers[who]; live {
				inRooms[who] = true
			}
		}
		if _, live := s.peers[room.owner]; live {
			inRooms[room.owner] = true
		}
		if room.data.Type == "TTLRound" && staging[room.owner] {
			continue
		}
		lobby := lobbyOf(id, room)
		if round, ok := active[room.owner]; ok && room.owner.pid != 0 {
			lobby.Playing, lobby.StartedAt = true, round.playingSince
		}
		lobbies = append(lobbies, lobby)
	}
	return game.Stats{PlayersOnline: len(s.peers), PlayersInLobbies: len(inRooms), Lobbies: lobbies}
}

// roomPlayers is a room's distinct members and its host.
func roomPlayers(room sessionRecord) []uint32 {
	players := uniqueMembers(room)
	if room.owner.pid != 0 && !roomMember(room, room.owner.pid) {
		players = append(players, room.owner.pid)
	}
	return players
}

func lobbyOf(id uint32, room sessionRecord) game.Lobby {
	number := func(key string) int {
		n, _ := strconv.Atoi(room.fields[key])
		return n
	}
	flag := func(key string) bool { return room.fields[key] == "1" }
	lobby := game.Lobby{ID: strconv.FormatUint(uint64(id), 10), Players: len(roomPlayers(room)), MaxPlayers: number("maxPlayers"),
		GameType: "game type " + room.fields["gameType"], Map: "level " + room.fields["levelIndex"],
		Attributes: map[string]any{"time_limit": number("timeLimit"), "private": flag("isPrivate")}}
	if room.data.Type == "TTLRound" {
		return lobby
	}
	for key, field := range map[string]string{"score_limit": "scoreLimit", "tag_limit": "tagLimit", "best_of_series": "bestOfSeries"} {
		lobby.Attributes[key] = number(field)
	}
	for key, field := range map[string]string{"ranked": "isRanked", "players_respawn": "playersRespawn", "friendly_fire": "friendlyFire",
		"apprehension": "apprehension", "arcade_damage": "arcadeDamage", "self_damage": "selfDamage", "alternating_teams": "alternatingTeams"} {
		lobby.Attributes[key] = flag(field)
	}
	return lobby
}
