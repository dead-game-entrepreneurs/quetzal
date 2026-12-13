package app

import (
	"encoding/json"
	"math"
	"net/http"
	"regexp"
	"sort"
	"time"
	"unicode/utf8"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
)

// StatsPath serves the public stats document (docs/stats-api.md). Tenants may
// not claim it or anything else under /api/.
const StatsPath = "/api/v1/stats"

// statsService is Quetzal's name in the revival-stats/v1 document.
const statsService = "quetzal"

type statsDocument struct {
	Schema      string      `json:"schema"`
	Service     string      `json:"service"`
	GeneratedAt string      `json:"generated_at"`
	Games       []statsGame `json:"games"`
}

type statsGame struct {
	Slug             string       `json:"slug"`
	Name             string       `json:"name"`
	Platform         string       `json:"platform"`
	PlayersOnline    int          `json:"players_online"`
	PlayersInLobbies int          `json:"players_in_lobbies"`
	Lobbies          []statsLobby `json:"lobbies"`
}

type statsLobby struct {
	ID         string         `json:"id"`
	State      string         `json:"state"`
	Players    int            `json:"players"`
	MaxPlayers *int           `json:"max_players"`
	GameType   *string        `json:"game_type"`
	Map        *string        `json:"map"`
	Attributes map[string]any `json:"attributes"`
	StartedAt  *string        `json:"started_at"`
}

var attributeKey = regexp.MustCompile(`^[a-z][a-z0-9_]{0,63}$`)

// statsHandler answers GET /api/v1/stats from each title's snapshot. It logs
// nothing: the document is polled.
func statsHandler(defs []game.Definition, now func() time.Time) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
			return
		}
		body, err := json.Marshal(buildStats(defs, now()))
		if err != nil {
			http.Error(w, "stats unavailable", http.StatusInternalServerError)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_, _ = w.Write(append(body, '\n'))
	})
}

func buildStats(defs []game.Definition, now time.Time) statsDocument {
	doc := statsDocument{Schema: "revival-stats/v1", Service: statsService, GeneratedAt: now.UTC().Format(time.RFC3339), Games: []statsGame{}}
	for _, def := range defs {
		name, platform := titleLabel(def)
		entry := statsGame{Slug: def.Key, Name: name, Platform: platform, Lobbies: []statsLobby{}}
		if def.Stats != nil {
			stats := def.Stats()
			entry.PlayersOnline = max(stats.PlayersOnline, 0)
			entry.PlayersInLobbies = min(max(stats.PlayersInLobbies, 0), entry.PlayersOnline)
			for _, lobby := range stats.Lobbies {
				entry.Lobbies = append(entry.Lobbies, statsLobbyOf(lobby))
			}
			// Decimal IDs in numeric order keep the document stable between polls.
			sort.SliceStable(entry.Lobbies, func(i, j int) bool {
				a, b := entry.Lobbies[i].ID, entry.Lobbies[j].ID
				return len(a) < len(b) || len(a) == len(b) && a < b
			})
		}
		doc.Games = append(doc.Games, entry)
	}
	return doc
}

// titleLabel is a title's name and platform, defaulting to its key and "unknown".
func titleLabel(def game.Definition) (name, platform string) {
	name, platform = def.Name, def.Platform
	if name == "" {
		name = def.Key
	}
	if platform == "" {
		platform = "unknown"
	}
	return name, platform
}

// statsLobbyOf enforces the schema's limits, so a title cannot publish an
// invalid document.
func statsLobbyOf(l game.Lobby) statsLobby {
	out := statsLobby{ID: truncate(l.ID, 64), State: "waiting", Players: max(l.Players, 0), Attributes: map[string]any{}}
	if out.ID == "" {
		out.ID = "unknown"
	}
	if l.Playing {
		out.State = "playing"
		if !l.StartedAt.IsZero() {
			started := l.StartedAt.UTC().Format(time.RFC3339)
			out.StartedAt = &started
		}
	}
	if l.MaxPlayers > 0 {
		capacity := l.MaxPlayers
		out.MaxPlayers = &capacity
	}
	if l.GameType != "" {
		value := truncate(l.GameType, 128)
		out.GameType = &value
	}
	if l.Map != "" {
		value := truncate(l.Map, 128)
		out.Map = &value
	}
	for key, value := range l.Attributes {
		if !attributeKey.MatchString(key) {
			continue
		}
		switch v := value.(type) {
		case bool, int, int8, int16, int32, int64, uint, uint8, uint16, uint32, uint64:
			out.Attributes[key] = v
		case float32:
			if !math.IsNaN(float64(v)) && !math.IsInf(float64(v), 0) {
				out.Attributes[key] = v
			}
		case float64:
			if !math.IsNaN(v) && !math.IsInf(v, 0) {
				out.Attributes[key] = v
			}
		case string:
			out.Attributes[key] = truncate(v, 128)
		}
	}
	return out
}

// truncate shortens s to at most n runes of valid UTF-8.
func truncate(s string, n int) string {
	if !utf8.ValidString(s) {
		s = string([]rune(s))
	}
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}
