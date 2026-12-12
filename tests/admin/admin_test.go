// Package admin_test checks the admin API end to end (docs/admin-api.md): an
// admin edits 25 to Life's message of the day on the running server and a
// signed-in player reads it over UDP.
package admin_test

import (
	"bufio"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net/http"
	"net/netip"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/admin"
	"github.com/dead-game-entrepreneurs/quetzal/internal/app"
	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/ttl25"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/quazaltest"
)

const (
	token  = "test-admin-token-0123456789abcdef"
	actor  = "editor@example.test"
	player = "MotdReader"
	// secret is message text that must never reach the logs.
	secret = "Double XP weekend, secret phrase 7f3a"
)

// lockedBuffer collects JSON log lines from every goroutine.
type lockedBuffer struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buf.String()
}

// records returns the log lines with this message.
func (b *lockedBuffer) records(msg string) []map[string]any {
	var found []map[string]any
	scanner := bufio.NewScanner(strings.NewReader(b.String()))
	for scanner.Scan() {
		var record map[string]any
		if json.Unmarshal(scanner.Bytes(), &record) == nil && record["msg"] == msg {
			found = append(found, record)
		}
	}
	return found
}

// server runs 25 to Life and a title without admin features, with the admin
// token set. It returns the stats listener's base URL and 25 to Life's auth
// and secure endpoints.
func server(t *testing.T, tokenFile string) (string, [2]netip.AddrPort, *lockedBuffer) {
	t.Helper()
	logs := &lockedBuffer{}
	log := slog.New(slog.NewJSONHandler(logs, nil))
	dir := filepath.Join(t.TempDir(), "ttl")
	quazaltest.Accounts(t, dir, player)
	ttl, err := ttl25.DefinitionOn(log, quazaltest.Loopback, storage.Dir(dir), quazaltest.Key(), nil, storage.NewMemoryNews(), make([]int, len(ttl25.Ports)))
	if err != nil {
		t.Fatal(err)
	}
	plain := game.Definition{Key: "plain", Name: "Plain", Platform: "PSP"}
	cfg := app.Config{Bind: "127.0.0.1", PublicIP: quazaltest.Loopback, StatsBind: "127.0.0.1"}
	if cfg.AdminToken, err = admin.LoadToken(tokenFile); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- app.RunTenants(ctx, cfg, []game.Definition{ttl, plain}, log) }()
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
	var ready map[string]any
	for deadline := time.Now().Add(3 * time.Second); ready == nil; time.Sleep(10 * time.Millisecond) {
		if records := logs.records("ready"); len(records) > 0 {
			ready = records[0]
		} else if time.Now().After(deadline) {
			t.Fatal("server not ready")
		}
	}
	var endpoints [2]netip.AddrPort
	for _, tenant := range ready["tenants"].([]any) {
		entry := tenant.(map[string]any)
		if entry["tenant"] == "25tolife" {
			udp := entry["udp"].([]any)
			endpoints = [2]netip.AddrPort{netip.MustParseAddrPort(udp[0].(string)), netip.MustParseAddrPort(udp[1].(string))}
		}
	}
	return "http://" + ready["stats"].(string), endpoints, logs
}

func writeToken(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "admin-token")
	if err := os.WriteFile(path, []byte(token+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

// do sends one admin request with the token and actor and returns the status
// and body.
func do(t *testing.T, method, url, body string) (int, []byte) {
	t.Helper()
	r, err := http.NewRequest(method, url, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	r.Header.Set("Authorization", "Bearer "+token)
	r.Header.Set("Content-Type", "application/json")
	if method != http.MethodGet {
		r.Header.Set("X-Revival-Actor", actor)
	}
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	if response.Header.Get("Content-Type") != "application/json" || response.Header.Get("Cache-Control") != "no-store" {
		t.Fatalf("%s %s headers %v", method, url, response.Header)
	}
	return response.StatusCode, data
}

// The capabilities document as docs/admin-api.md shows it: only titles with
// features are listed.
const wantCapabilities = `{
  "schema": "revival-admin/v1",
  "service": "quetzal",
  "games": [
    {
      "slug": "25tolife",
      "name": "25 to Life",
      "platform": "PS2",
      "features": {
        "news": {
          "kind": "motd",
          "locales": ["english", "french", "german", "spanish", "italian"],
          "max_items": 1,
          "dated": false,
          "headline": null,
          "body": { "max": 1024, "charset": "utf-8", "multiline": true },
          "shown": 1,
          "help": "Shown on the online menu. Players see the text for their console's language, or the default."
        }
      }
    }
  ]
}`

func sameJSON(t *testing.T, got []byte, want string) {
	t.Helper()
	var a, b any
	if err := json.Unmarshal(got, &a); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal([]byte(want), &b); err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(a, b) {
		t.Fatalf("got %s\nwant %s", got, want)
	}
}

func TestCapabilities(t *testing.T) {
	base, _, _ := server(t, writeToken(t))
	status, body := do(t, http.MethodGet, base+admin.Base+"/capabilities", "")
	if status != http.StatusOK {
		t.Fatal(status, string(body))
	}
	sameJSON(t, body, wantCapabilities)
	t.Logf("GET /capabilities: %s", body)
}

func TestMOTDEditedThroughAdminAPI(t *testing.T) {
	base, endpoints, logs := server(t, writeToken(t))
	news := base + admin.Base + "/games/25tolife/news"
	transport := quazaltest.Transport{Seed: ttl25.ChecksumSeed, Payload: "plain"}
	client, _ := quazaltest.Player(t, endpoints, transport, player, quazaltest.Password(player), 9)
	motd := func(locale string) string {
		t.Helper()
		r := ddl.NewReader(client.OK(101, 38, ddl.AppendString(nil, locale)))
		message := r.String(4096)
		if !r.Done() {
			t.Fatal("malformed MOTD reply")
		}
		return message
	}
	if got := motd("English"); got != "Welcome to Quetzal. Have fun!" {
		t.Fatalf("built-in welcome: %q", got)
	}
	if status, body := do(t, http.MethodGet, news, ""); status != 200 || string(body) != "{\"items\":[]}\n" {
		t.Fatalf("empty list: %d %s", status, body)
	}

	// PUT the French text first, then the default: GET lists default first.
	status, body := do(t, http.MethodPut, news+"/french", `{"body":"Bonjour à tous !"}`)
	if status != http.StatusOK {
		t.Fatal(status, string(body))
	}
	status, body = do(t, http.MethodPut, news+"/default", `{"locale":"","body":"  `+secret+`\r\nSee you online.\n"}`)
	if status != http.StatusOK {
		t.Fatal(status, string(body))
	}
	var item admin.NewsItem
	if err := json.Unmarshal(body, &item); err != nil || item.ID != "default" || item.Locale != "" || item.Published != nil ||
		item.Body != secret+"\nSee you online." || item.UpdatedBy == nil || *item.UpdatedBy != actor {
		t.Fatalf("PUT reply %s %v", body, err)
	}
	if _, err := time.Parse(time.RFC3339, item.UpdatedAt); err != nil || !strings.HasSuffix(item.UpdatedAt, "Z") {
		t.Fatalf("updated_at %q", item.UpdatedAt)
	}
	status, body = do(t, http.MethodGet, news, "")
	var list struct{ Items []admin.NewsItem }
	if status != 200 || json.Unmarshal(body, &list) != nil || len(list.Items) != 2 || list.Items[0].ID != "default" || list.Items[1].ID != "french" || list.Items[1].Locale != "french" {
		t.Fatalf("list %d %s", status, body)
	}

	// The same connection sees each edit on its next request: no restart.
	if got := motd("fr-FR"); got != "Bonjour à tous !" {
		t.Fatalf("French: %q", got)
	}
	if got := motd("German"); got != secret+"\nSee you online." {
		t.Fatalf("German falls back to default: %q", got)
	}
	do(t, http.MethodPut, news+"/default", `{"body":"Edited"}`)
	if got := motd("English"); got != "Edited" {
		t.Fatalf("edit not served: %q", got)
	}

	// The game's rules: 422 naming the field.
	for payload, field := range map[string]string{
		`{"body":"   "}`: "body",
		`{"body":"` + strings.Repeat("x", 1025) + `"}`: "body",
		`{"body":"bell\u0007"}`:                        "body",
		`{"body":"x","published":"2026-12-12"}`:        "published",
		`{"body":"x","locale":"german"}`:               "locale",
	} {
		status, body := do(t, http.MethodPut, news+"/french", payload)
		var e struct {
			Error struct{ Code, Message, Field string }
		}
		if status != 422 || json.Unmarshal(body, &e) != nil || e.Error.Code != "invalid" || e.Error.Field != field || e.Error.Message == "" {
			t.Fatalf("%s: %d %s", payload, status, body)
		}
	}
	if got := motd("French"); got != "Bonjour à tous !" {
		t.Fatalf("a refused edit changed the message: %q", got)
	}

	// Calls the feature does not have, and unknown games and items.
	for _, c := range []struct {
		method, url string
		status      int
	}{
		{http.MethodPost, news, 405},
		{http.MethodGet, base + admin.Base + "/games/plain/news", 404},
		{http.MethodGet, base + admin.Base + "/games/unknown/news", 404},
		{http.MethodPut, news + "/japanese", 404},
		{http.MethodDelete, news + "/german", 404},
	} {
		if status, body := do(t, c.method, c.url, `{"body":"x"}`); status != c.status {
			t.Fatalf("%s %s: %d %s", c.method, c.url, status, body)
		}
	}

	// Deleting a language falls back to default; deleting default to the welcome.
	if status, body := do(t, http.MethodDelete, news+"/french", ""); status != http.StatusNoContent || len(body) != 0 {
		t.Fatal(status, string(body))
	}
	if got := motd("French"); got != "Edited" {
		t.Fatalf("after deleting French: %q", got)
	}
	if status, _ := do(t, http.MethodDelete, news+"/default", ""); status != http.StatusNoContent {
		t.Fatal(status)
	}
	if got := motd("French"); got != "Welcome to Quetzal. Have fun!" {
		t.Fatalf("after deleting default: %q", got)
	}

	changes := logs.records("admin change")
	if len(changes) != 5 {
		t.Fatalf("%d admin change lines", len(changes))
	}
	first := changes[0]
	if first["actor"] != actor || first["game"] != "25tolife" || first["feature"] != "news" || first["action"] != "put" || first["id"] != "french" || first["level"] != "INFO" {
		t.Fatalf("admin change %v", first)
	}
	if last := changes[4]; last["action"] != "delete" || last["id"] != "default" {
		t.Fatalf("last change %v", last)
	}
	if strings.Contains(logs.String(), "secret phrase") || strings.Contains(logs.String(), "Bonjour") {
		t.Fatal("message text was logged")
	}
}

func TestTokenRequiredAndOffWhenUnset(t *testing.T) {
	base, _, _ := server(t, writeToken(t))
	for _, auth := range []string{"", "Bearer wrong-token-wrong-token-wrong-token", "Basic " + token} {
		r, _ := http.NewRequest(http.MethodGet, base+admin.Base+"/capabilities", nil)
		if auth != "" {
			r.Header.Set("Authorization", auth)
		}
		response, err := http.DefaultClient.Do(r)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(response.Body)
		response.Body.Close()
		if response.StatusCode != http.StatusUnauthorized || !strings.Contains(string(body), `"code":"unauthorized"`) {
			t.Fatalf("%q: %d %s", auth, response.StatusCode, body)
		}
	}
	r, _ := http.NewRequest(http.MethodPut, base+admin.Base+"/games/25tolife/news/default", strings.NewReader(`{"body":"x"}`))
	r.Header.Set("Authorization", "Bearer "+token)
	response, err := http.DefaultClient.Do(r)
	if err != nil {
		t.Fatal(err)
	}
	response.Body.Close()
	if response.StatusCode != http.StatusBadRequest {
		t.Fatalf("write without actor: %d", response.StatusCode)
	}

	off, _, _ := server(t, "")
	for _, path := range []string{"", "/capabilities", "/games/25tolife/news"} {
		if status, body := do(t, http.MethodGet, off+admin.Base+path, ""); status != http.StatusNotFound || !strings.Contains(string(body), `"code":"not_found"`) {
			t.Fatalf("API off, %s: %d %s", path, status, body)
		}
	}
}
