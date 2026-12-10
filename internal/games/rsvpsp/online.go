package rsvpsp

import (
	"strconv"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
)

// Names of the SparkGame mode and map values observed in retail captures
// (docs/games/rsvpsp/analysis.md); other values are reported raw.
var (
	sparkModes = map[uint32]string{1: "Survival", 2: "Team Survival"}
	sparkMaps  = map[uint32]string{2: "Prison", 4: "Bank", 5: "Import/Export"}
)

// stats lists every hosted game, playing from the host's first 60/19, and skips
// the description (it names the host); see docs/games/rsvpsp/analysis.md#stats.
func (g *games) stats() game.Stats {
	g.mu.Lock()
	defer g.mu.Unlock()
	inGames := map[uint32]bool{}
	var lobbies []game.Lobby
	for id, m := range g.byID {
		for _, pid := range m.players {
			if _, online := g.peers[pid]; online {
				inGames[pid] = true
			}
		}
		lobby := game.Lobby{ID: strconv.FormatUint(uint64(id), 10), Players: len(m.players), MaxPlayers: maxPlayers,
			Playing: m.started, StartedAt: m.startedAt, Attributes: map[string]any{}}
		if mode, level, ok := sparkSettings(m.record); ok {
			lobby.GameType = named(sparkModes, mode, "mode ")
			lobby.Map = named(sparkMaps, level, "map ")
		}
		lobbies = append(lobbies, lobby)
	}
	// One registration per account (SingleRegistration), so accounts are sessions.
	return game.Stats{PlayersOnline: len(g.peers), PlayersInLobbies: len(inGames), Lobbies: lobbies}
}

// sparkSettings reads the seventh (mode) and eighth (map) of the record's
// twelve u32 fields, after the description and a bool.
func sparkSettings(record []byte) (mode, level uint32, ok bool) {
	if len(record) < 4+baseFixed {
		return 0, 0, false
	}
	r := ddl.NewReader(record[4+baseFixed:])
	r.String(maxDescription)
	r.Bool()
	var values [12]uint32
	for i := range values {
		values[i] = r.U32()
	}
	return values[6], values[7], r.Err() == nil
}

func named(names map[uint32]string, value uint32, raw string) string {
	if name, ok := names[value]; ok {
		return name
	}
	return raw + strconv.FormatUint(uint64(value), 10)
}
