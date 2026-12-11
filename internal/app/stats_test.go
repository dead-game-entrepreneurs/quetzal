package app

import (
	"encoding/json"
	"io"
	"math"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
)

// The stats document is served on the loopback stats listener only; a single
// tenant's "/" on the public listener must not serve it either.
func TestStatsServedOnlyOnStatsListener(t *testing.T) {
	def := game.Definition{Key: "solo", Name: "Solo", Platform: "PS2",
		HTTP: http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, "tenant") }),
		Stats: func() game.Stats {
			return game.Stats{PlayersOnline: 1}
		}}
	h := launchTenants(t, Config{Bind: "127.0.0.1", StatsBind: "127.0.0.1"}, []game.Definition{def})
	public, err := http.Get(h.http + StatsPath)
	if err != nil {
		t.Fatal(err)
	}
	public.Body.Close()
	if public.StatusCode != http.StatusNotFound {
		t.Fatalf("public listener status %d", public.StatusCode)
	}
	health, err := http.Get(h.stats + "/healthz")
	if err != nil {
		t.Fatal(err)
	}
	health.Body.Close()
	if health.StatusCode != http.StatusOK {
		t.Fatalf("stats listener /healthz status %d", health.StatusCode)
	}
	response, err := http.Get(h.stats + StatsPath)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK || response.Header.Get("Content-Type") != "application/json" ||
		response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("status %d, headers %v", response.StatusCode, response.Header)
	}
	var doc statsDocument
	if err := json.NewDecoder(response.Body).Decode(&doc); err != nil {
		t.Fatal(err)
	}
	if doc.Service != "quetzal" || len(doc.Games) != 1 || doc.Games[0].Slug != "solo" || doc.Games[0].PlayersOnline != 1 {
		t.Fatalf("document %+v", doc)
	}
	post, err := http.Post(h.stats+StatsPath, "text/plain", strings.NewReader("x"))
	if err != nil {
		t.Fatal(err)
	}
	post.Body.Close()
	if post.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("POST status %d", post.StatusCode)
	}
}

func TestStatsDocumentEnforcesSchemaLimits(t *testing.T) {
	now := time.Date(2026, 12, 10, 15, 43, 0, 0, time.FixedZone("x", 3600))
	started := time.Date(2026, 12, 10, 15, 31, 2, 0, time.UTC)
	defs := []game.Definition{
		{Key: "quiet"},
		{Key: "busy", Name: "Busy", Platform: "PSP", Stats: func() game.Stats {
			return game.Stats{PlayersOnline: 2, PlayersInLobbies: 9, Lobbies: []game.Lobby{
				{ID: "10", Players: -1, MaxPlayers: 0, StartedAt: started},
				{ID: "9", Playing: true, Players: 2, MaxPlayers: 8, GameType: strings.Repeat("g", 200), Map: "map 7", StartedAt: started,
					Attributes: map[string]any{"friendly_fire": true, "BadKey": 1, "time_limit": uint32(10), "nan": math.NaN(), "list": []int{1}}},
			}}
		}},
	}
	doc := buildStats(defs, now)
	if doc.GeneratedAt != "2026-12-10T14:43:00Z" {
		t.Fatalf("generated_at %q", doc.GeneratedAt)
	}
	quiet := doc.Games[0]
	if quiet.Name != "quiet" || quiet.Platform == "" || quiet.Lobbies == nil || quiet.PlayersOnline != 0 {
		t.Fatalf("quiet title %+v", quiet)
	}
	busy := doc.Games[1]
	if busy.PlayersInLobbies != 2 || len(busy.Lobbies) != 2 || busy.Lobbies[0].ID != "9" {
		t.Fatalf("busy title %+v", busy)
	}
	playing, waiting := busy.Lobbies[0], busy.Lobbies[1]
	if playing.State != "playing" || *playing.StartedAt != "2026-12-10T15:31:02Z" || len([]rune(*playing.GameType)) != 128 || *playing.MaxPlayers != 8 {
		t.Fatalf("playing lobby %+v", playing)
	}
	if len(playing.Attributes) != 2 || playing.Attributes["friendly_fire"] != true || playing.Attributes["time_limit"] != uint32(10) {
		t.Fatalf("attributes %v", playing.Attributes)
	}
	if waiting.State != "waiting" || waiting.StartedAt != nil || waiting.MaxPlayers != nil || waiting.Players != 0 || waiting.GameType != nil || waiting.Map != nil {
		t.Fatalf("waiting lobby %+v", waiting)
	}
}
