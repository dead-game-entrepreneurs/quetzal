// Package stats_test checks GET /api/v1/stats (docs/stats-api.md) end to end:
// players sign in and host over UDP, and the document is read over HTTP from
// the running server.
package stats_test

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/dead-game-entrepreneurs/quetzal/internal/app"
	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/commandos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/ttl25"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/quazaltest"
)

// Synthetic names that must never reach the public document.
var (
	players  = []string{"StatsAlpha", "StatsBravo"}
	roomName = "SecretRoomName"
	level    = "SecretLevelName"
)

// server runs 25 to Life and Commandos with the real HTTP listener and returns
// its base URL and each title's UDP endpoints from /healthz.
func server(t *testing.T) (string, map[string][]netip.AddrPort) {
	t.Helper()
	t.Setenv("QUETZAL_TTL_MOTD_FILE", "")
	root := t.TempDir()
	store, err := accounts.OpenGlobal(filepath.Join(root, "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range players {
		if _, err := store.Create(name, kerberos.InitialKey([]byte(quazaltest.Password(name)))); err != nil {
			t.Fatal(err)
		}
	}
	for _, dir := range []string{"ttl", "commandos"} {
		if err := os.MkdirAll(filepath.Join(root, dir), 0o700); err != nil {
			t.Fatal(err)
		}
	}
	logs := &quazaltest.Logs{}
	ttl, err := ttl25.DefinitionOn(logs.Logger(), quazaltest.Loopback, storage.Dir(filepath.Join(root, "ttl")), quazaltest.Key(), store, make([]int, len(ttl25.Ports)))
	if err != nil {
		t.Fatal(err)
	}
	cc := commandos.DefaultConfig()
	cc.Bind, cc.PublicIP, cc.StateDir, cc.Accounts = quazaltest.Loopback, quazaltest.Loopback, filepath.Join(root, "commandos"), store
	cc.AuthPort, cc.SecurePort, cc.RelayMode = 0, 0, "direct"
	cs, err := commandos.Definition(logs.Logger(), cc, quazaltest.Key())
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	cfg := app.Config{Bind: "127.0.0.1", PublicIP: quazaltest.Loopback}
	go func() { done <- app.RunTenants(ctx, cfg, []game.Definition{ttl, cs}, logs.Logger()) }()
	t.Cleanup(func() {
		cancel()
		select {
		case err := <-done:
			if err != nil && !errors.Is(err, context.Canceled) {
				t.Errorf("shutdown: %v", err)
			}
		case <-time.After(3 * time.Second):
			t.Error("shutdown timed out")
		}
	})
	var base string
	for deadline := time.Now().Add(3 * time.Second); base == ""; time.Sleep(10 * time.Millisecond) {
		if record, ok := logs.Find("ready", nil); ok {
			base = "http://" + record["http"].(string)
		} else if time.Now().After(deadline) {
			t.Fatal("server not ready")
		}
	}
	var health struct {
		Tenants []struct {
			Tenant string
			UDP    []string
		}
	}
	if err := json.Unmarshal(get(t, base+"/healthz"), &health); err != nil {
		t.Fatal(err)
	}
	endpoints := map[string][]netip.AddrPort{}
	for _, tenant := range health.Tenants {
		for _, address := range tenant.UDP {
			endpoints[tenant.Tenant] = append(endpoints[tenant.Tenant], netip.MustParseAddrPort(address))
		}
	}
	return base, endpoints
}

func get(t *testing.T, url string) []byte {
	t.Helper()
	response, err := http.Get(url)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	if err != nil || response.StatusCode != http.StatusOK {
		t.Fatalf("GET %s: %d %v", url, response.StatusCode, err)
	}
	return body
}

// host signs both players in to 25 to Life; the first hosts a staging room
// both join, then starts its round.
func host(t *testing.T, endpoints []netip.AddrPort) {
	t.Helper()
	transport := quazaltest.Transport{Seed: ttl25.ChecksumSeed, Payload: "plain"}
	pair := [2]netip.AddrPort{endpoints[0], endpoints[1]}
	alpha, _ := quazaltest.Player(t, pair, transport, players[0], quazaltest.Password(players[0]), 7)
	bravo, _ := quazaltest.Player(t, pair, transport, players[1], quazaltest.Password(players[1]), 8)
	// Gathering header (min 1, max 16), room name, level name, then levelIndex
	// 13, gameType 2, timeLimit 240, scoreLimit 50, tagLimit, bestOfSeries,
	// maxPlayers 16, reservedPlayers, totalConnectedPlayers and nine flags
	// (friendlyFire set).
	var body []byte
	for _, v := range []uint32{0, 0, 0, 1 | 16<<16, 7, 0, 16, 0} {
		body = ddl.AppendU32(body, v)
	}
	body = ddl.AppendString(body, roomName)
	body = ddl.AppendString(body, level)
	for _, v := range []uint32{13, 2, 240, 50, 0, 0, 16, 0, 1} {
		body = ddl.AppendU32(body, v)
	}
	body = append(body, 0, 0, 0, 0, 1, 0, 0, 0, 0)
	session := ddl.NewReader(alpha.OK(21, 1, ddl.AppendAny(nil, ddl.AnyData{Type: "TTLSession", Payload: append(ddl.AppendU32(nil, uint32(len(body))), body...)})))
	gid := session.U32()
	for _, player := range []*quazaltest.Client{alpha, bravo} {
		if r := player.OK(21, 11, ddl.AppendString(ddl.AppendU32(nil, gid), players[0])); !bytes.Equal(r, []byte{1}) {
			t.Fatalf("join %d: %x", gid, r)
		}
	}
	// The host's round: isPrivate, levelIndex, gameType, timeLimit, level name, ranking.
	body = nil
	for _, v := range []uint32{0, 0, 0, 1 | 16<<16, 7, 0, 16, 0} {
		body = ddl.AppendU32(body, v)
	}
	body = ddl.AppendString(body, roomName)
	body = append(body, 0)
	for _, v := range []uint32{13, 2, 240} {
		body = ddl.AppendU32(body, v)
	}
	body = ddl.AppendString(body, level)
	body = ddl.AppendU32(body, 0)
	round := ddl.NewReader(alpha.OK(21, 1, ddl.AppendAny(nil, ddl.AnyData{Type: "TTLRound", Payload: append(ddl.AppendU32(nil, uint32(len(body))), body...)})))
	if r := alpha.OK(21, 30, ddl.AppendU32(ddl.AppendU32(nil, round.U32()), 2)); !bytes.Equal(r, []byte{1}) {
		t.Fatalf("round state: %x", r)
	}
}

func TestStatsDocumentMatchesSchema(t *testing.T) {
	base, endpoints := server(t)
	host(t, endpoints["25tolife"])
	response, err := http.Get(base + app.StatsPath)
	if err != nil {
		t.Fatal(err)
	}
	body, _ := io.ReadAll(response.Body)
	response.Body.Close()
	if response.Header.Get("Content-Type") != "application/json" || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("headers %v", response.Header)
	}
	validate(t, body)
	var doc struct {
		Service string
		Games   []struct {
			Slug             string
			PlayersOnline    int `json:"players_online"`
			PlayersInLobbies int `json:"players_in_lobbies"`
			Lobbies          []map[string]any
		}
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	ttl := doc.Games[0]
	if doc.Service != "quetzal" || ttl.Slug != "25tolife" || ttl.PlayersOnline != 2 || ttl.PlayersInLobbies != 2 || len(ttl.Lobbies) != 1 {
		t.Fatalf("25 to Life entry: %s", body)
	}
	lobby := ttl.Lobbies[0]
	attributes := lobby["attributes"].(map[string]any)
	if lobby["state"] != "playing" || lobby["started_at"] == nil || lobby["players"] != 2.0 || lobby["max_players"] != 16.0 ||
		lobby["game_type"] != "game type 2" || lobby["map"] != "level 13" || attributes["time_limit"] != 240.0 || attributes["friendly_fire"] != true {
		t.Fatalf("lobby: %v", lobby)
	}
}

func TestStatsDocumentHasNoNamesOrAddresses(t *testing.T) {
	base, endpoints := server(t)
	host(t, endpoints["25tolife"])
	body := strings.ToLower(string(get(t, base+app.StatsPath)))
	for _, secret := range append([]string{roomName, level, "127.0.0.1"}, players...) {
		if strings.Contains(body, strings.ToLower(secret)) {
			t.Errorf("document contains %q: %s", secret, body)
		}
	}
	for _, endpoint := range endpoints["25tolife"] {
		if port := endpoint.Port(); strings.Contains(body, ":"+strconv.Itoa(int(port))) {
			t.Errorf("document contains port %d: %s", port, body)
		}
	}
}

func TestStatsListsTitleWithNobodyOnline(t *testing.T) {
	base, _ := server(t)
	body := get(t, base+app.StatsPath)
	validate(t, body)
	var doc struct {
		Games []map[string]any
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		t.Fatal(err)
	}
	if len(doc.Games) != 2 {
		t.Fatalf("games: %s", body)
	}
	for i, want := range []struct{ slug, name, platform string }{{"25tolife", "25 to Life", "PS2"}, {"commandos", "Commandos Strike Force", "PS2"}} {
		g := doc.Games[i]
		lobbies, ok := g["lobbies"].([]any)
		if g["slug"] != want.slug || g["name"] != want.name || g["platform"] != want.platform ||
			g["players_online"] != 0.0 || g["players_in_lobbies"] != 0.0 || !ok || len(lobbies) != 0 {
			t.Fatalf("game %d: %v", i, g)
		}
	}
}

// validate checks a document against the shared revival-stats/v1 schema.
func validate(t *testing.T, body []byte) {
	t.Helper()
	file, err := os.Open(filepath.Join("testdata", "stats-v1.schema.json"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	schemaDoc, err := jsonschema.UnmarshalJSON(file)
	if err != nil {
		t.Fatal(err)
	}
	compiler := jsonschema.NewCompiler()
	compiler.AssertFormat()
	const id = "https://github.com/dead-game-entrepreneurs/revival-stats/v1"
	if err := compiler.AddResource(id, schemaDoc); err != nil {
		t.Fatal(err)
	}
	schema, err := compiler.Compile(id)
	if err != nil {
		t.Fatal(err)
	}
	instance, err := jsonschema.UnmarshalJSON(bytes.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if err := schema.Validate(instance); err != nil {
		t.Fatalf("document does not match the schema: %v\n%s", err, body)
	}
}
