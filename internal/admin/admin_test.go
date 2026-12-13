package admin

import (
	"bytes"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

const testToken = "0123456789abcdef0123456789abcdef"

// fakeNews records calls; its Put accepts any body.
type fakeNews struct {
	kind  string
	puts  []NewsInput
	actor string
}

func (f *fakeNews) Descriptor() NewsDescriptor {
	return NewsDescriptor{Kind: f.kind, Locales: []string{"french"}, MaxItems: 1, Body: BodyRules{Max: 10, Charset: "utf-8"}}
}
func (f *fakeNews) List() ([]NewsItem, error) { return nil, nil }
func (f *fakeNews) Create(in NewsInput, actor string) (NewsItem, error) {
	return NewsItem{ID: "7", Body: in.Body}, nil
}
func (f *fakeNews) Put(id string, in NewsInput, actor string) (NewsItem, error) {
	if in.Body == "bad" {
		return NewsItem{}, &Invalid{Field: "body", Message: "Too bad."}
	}
	f.puts, f.actor = append(f.puts, in), actor
	return NewsItem{ID: id, Body: in.Body}, nil
}
func (f *fakeNews) Delete(id string) error { return ErrNotFound }

func tokenFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "admin-token")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestLoadToken(t *testing.T) {
	if token, err := LoadToken(""); err != nil || token.Enabled() {
		t.Fatal("unset path must turn the API off", err)
	}
	if _, err := LoadToken(tokenFile(t, strings.Repeat("x", 31)+"\n")); err == nil {
		t.Fatal("short token accepted")
	}
	if _, err := LoadToken(filepath.Join(t.TempDir(), "missing")); err == nil {
		t.Fatal("missing file accepted")
	}
	token, err := LoadToken(tokenFile(t, "  "+testToken+"\n"))
	if err != nil || !token.matches(testToken) || token.matches(testToken+"x") {
		t.Fatal("trimmed token", err)
	}
	if s := fmt.Sprintf("%v %+v", token, struct{ T Token }{token}); strings.Contains(s, testToken) || !strings.Contains(s, "[set]") {
		t.Fatal("token printed", s)
	}
}

type call struct {
	method, path, auth, actor, body string
	status                          int
	code                            string
}

func TestRoutingAuthAndErrors(t *testing.T) {
	token, err := LoadToken(tokenFile(t, testToken))
	if err != nil {
		t.Fatal(err)
	}
	motd, posts := &fakeNews{kind: KindMOTD}, &fakeNews{kind: KindPosts}
	var logs bytes.Buffer
	h := Handler(Config{Service: "quetzal", Token: token, Log: slog.New(slog.NewJSONHandler(&logs, nil)), Games: []Game{
		{Slug: "motdgame", Name: "MOTD Game", Platform: "PS2", Features: Features{News: motd}},
		{Slug: "postgame", Name: "Post Game", Platform: "PS2", Features: Features{News: posts}},
		{Slug: "plain", Name: "Plain", Platform: "PS2"},
	}})
	bearer := "Bearer " + testToken
	for _, c := range []call{
		{"GET", "/capabilities", "", "", "", 401, "unauthorized"},
		{"GET", "/capabilities", "Bearer wrong", "", "", 401, "unauthorized"},
		{"GET", "/capabilities", testToken, "", "", 401, "unauthorized"},
		{"GET", "/capabilities", bearer, "", "", 200, ""},
		{"GET", "/capabilities", "bearer " + testToken, "", "", 200, ""},
		{"POST", "/capabilities", bearer, "a", "", 405, "not_allowed"},
		{"GET", "", bearer, "", "", 404, "not_found"},
		{"GET", "/games/nope/news", bearer, "", "", 404, "not_found"},
		{"GET", "/games/plain/news", bearer, "", "", 404, "not_found"},
		{"GET", "/games/motdgame/bans", bearer, "", "", 404, "not_found"},
		{"GET", "/games/motdgame/news", bearer, "", "", 200, ""},
		{"PUT", "/games/motdgame/news/japanese", bearer, "a", `{"body":"x"}`, 404, "not_found"},
		{"POST", "/games/motdgame/news", bearer, "a", `{"body":"x"}`, 405, "not_allowed"},
		{"GET", "/games/motdgame/news/default", bearer, "", "", 405, "not_allowed"},
		{"PUT", "/games/motdgame/news/default", bearer, "", `{"body":"x"}`, 400, "bad_request"},
		{"PUT", "/games/motdgame/news/default", bearer, "   ", `{"body":"x"}`, 400, "bad_request"},
		{"PUT", "/games/motdgame/news/default", bearer, strings.Repeat("a", 255), `{"body":"x"}`, 400, "bad_request"},
		{"DELETE", "/games/motdgame/news/default", bearer, "", "", 400, "bad_request"},
		{"PUT", "/games/motdgame/news/default", bearer, "a", `{"body":"x","extra":1}`, 400, "bad_request"},
		{"PUT", "/games/motdgame/news/default", bearer, "a", `{"body":`, 400, "bad_request"},
		{"PUT", "/games/motdgame/news/default", bearer, "a", `{"body":"x"} {}`, 400, "bad_request"},
		{"PUT", "/games/motdgame/news/default", bearer, "a", `{"body":"` + strings.Repeat("x", 64<<10) + `"}`, 400, "bad_request"},
		{"PUT", "/games/motdgame/news/default", bearer, "a", `{"body":"bad"}`, 422, "invalid"},
		{"DELETE", "/games/motdgame/news/french", bearer, "a", "", 404, "not_found"},
		{"PUT", "/games/motdgame/news/french", bearer, "editor@example.test", `{"body":"  Salut\r\nà tous \n"}`, 200, ""},
		{"POST", "/games/postgame/news", bearer, "a", `{"body":"x"}`, 201, ""},
	} {
		r := httptest.NewRequest(c.method, Base+c.path, strings.NewReader(c.body))
		if c.auth != "" {
			r.Header.Set("Authorization", c.auth)
		}
		if c.actor != "" {
			r.Header.Set("X-Revival-Actor", c.actor)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		label := c.method + " " + c.path
		if w.Code != c.status || w.Header().Get("Content-Type") != "application/json" || w.Header().Get("Cache-Control") != "no-store" {
			t.Fatalf("%s: %d %v %s", label, w.Code, w.Header(), w.Body)
		}
		if c.code == "" {
			continue
		}
		var body struct {
			Error struct{ Code, Message, Field string }
		}
		if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || body.Error.Code != c.code || body.Error.Message == "" {
			t.Fatalf("%s: error body %s", label, w.Body)
		}
		if c.status == 422 && body.Error.Field != "body" {
			t.Fatalf("%s: field %q", label, body.Error.Field)
		}
		if c.status == 405 && w.Header().Get("Allow") == "" {
			t.Fatalf("%s: no Allow header", label)
		}
	}
	// Bodies are normalized before the module sees them; the actor is passed on.
	if len(motd.puts) != 1 || motd.puts[0].Body != "Salut\nà tous" || motd.actor != "editor@example.test" {
		t.Fatalf("normalized put %+v %q", motd.puts, motd.actor)
	}
	if !strings.Contains(logs.String(), `"msg":"admin change","actor":"editor@example.test","game":"motdgame","feature":"news","action":"put","id":"french"`) {
		t.Fatal("change not logged", logs.String())
	}
	if strings.Contains(logs.String(), "Salut") {
		t.Fatal("message text logged", logs.String())
	}
}

func TestOffWithoutToken(t *testing.T) {
	h := Handler(Config{Service: "quetzal", Games: []Game{{Slug: "motdgame", Features: Features{News: &fakeNews{kind: KindMOTD}}}}})
	for _, path := range []string{"", "/", "/capabilities", "/games/motdgame/news"} {
		r := httptest.NewRequest(http.MethodGet, Base+path, nil)
		r.Header.Set("Authorization", "Bearer "+testToken)
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		if w.Code != http.StatusNotFound || !strings.Contains(w.Body.String(), `"code":"not_found"`) {
			t.Fatalf("%s: %d %s", path, w.Code, w.Body)
		}
	}
}
