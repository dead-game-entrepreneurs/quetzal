// Package admin serves the revival admin API (docs/admin-api.md) on the
// loopback stats listener. Titles contribute features through Features in
// their game.Definition; this package routes, checks the bearer token and
// the actor, and logs every change.
package admin

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"
)

// Base is the API's path prefix.
const Base = "/api/admin/v1"

// maxBody bounds request bodies (64 KiB).
const maxBody = 64 << 10

// Features are what one title offers the admin API; nil fields are
// features it does not implement.
type Features struct {
	News News
}

func (f Features) empty() bool { return f.News == nil }

// Game is one enabled title, named as in the stats document.
type Game struct {
	Slug, Name, Platform string
	Features             Features
}

// Token is the API's bearer token. Only its SHA-256 is kept, so the token
// itself is never printed; the zero Token turns the API off.
type Token struct {
	sum [sha256.Size]byte
	set bool
}

// LoadToken reads the token from path (QUETZAL_ADMIN_TOKEN_FILE). An empty
// path turns the API off.
func LoadToken(path string) (Token, error) {
	if path == "" {
		return Token{}, nil
	}
	f, err := os.Open(path)
	if err != nil {
		return Token{}, fmt.Errorf("QUETZAL_ADMIN_TOKEN_FILE: %w", err)
	}
	defer f.Close()
	data, err := io.ReadAll(io.LimitReader(f, 4097))
	if err != nil {
		return Token{}, fmt.Errorf("QUETZAL_ADMIN_TOKEN_FILE: %w", err)
	}
	token := strings.TrimSpace(string(data))
	if len(data) > 4096 || utf8.RuneCountInString(token) < 32 {
		return Token{}, errors.New("QUETZAL_ADMIN_TOKEN_FILE must hold a token of 32 to 4096 characters")
	}
	return Token{sum: sha256.Sum256([]byte(token)), set: true}, nil
}

// Enabled reports whether a token is configured.
func (t Token) Enabled() bool { return t.set }

// String never reveals the token.
func (t Token) String() string {
	if t.set {
		return "[set]"
	}
	return "[off]"
}

// LogValue keeps the token out of structured logs.
func (t Token) LogValue() slog.Value { return slog.StringValue(t.String()) }

// matches compares in constant time; hashing first hides the length too.
func (t Token) matches(presented string) bool {
	sum := sha256.Sum256([]byte(presented))
	return t.set && subtle.ConstantTimeCompare(sum[:], t.sum[:]) == 1
}

// Config is what Handler serves.
type Config struct {
	Service string // "quetzal"
	Token   Token
	Games   []Game
	Log     *slog.Logger
}

// Handler serves every path under Base. Without a token each one answers 404.
func Handler(c Config) http.Handler {
	if c.Log == nil {
		c.Log = slog.Default()
	}
	return &handler{c}
}

type handler struct{ c Config }

type errorBody struct {
	Error struct {
		Code    string `json:"code"`
		Message string `json:"message"`
		Field   string `json:"field,omitempty"`
	} `json:"error"`
}

func reply(w http.ResponseWriter, status int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	if v != nil {
		body, _ := json.Marshal(v)
		_, _ = w.Write(append(body, '\n'))
	}
}

func fail(w http.ResponseWriter, status int, code, message, field string) {
	var body errorBody
	body.Error.Code, body.Error.Message, body.Error.Field = code, message, field
	reply(w, status, body)
}

func notFound(w http.ResponseWriter, message string) {
	fail(w, http.StatusNotFound, "not_found", message, "")
}

func notAllowed(w http.ResponseWriter, allow ...string) {
	w.Header().Set("Allow", strings.Join(allow, ", "))
	fail(w, http.StatusMethodNotAllowed, "not_allowed", "This call is not supported here.", "")
}

func (h *handler) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	path, ok := strings.CutPrefix(r.URL.Path, Base)
	if !ok || !h.c.Token.Enabled() {
		notFound(w, "Not found.")
		return
	}
	// The scheme name is case-insensitive (RFC 9110).
	auth := r.Header.Get("Authorization")
	if len(auth) < 7 || !strings.EqualFold(auth[:7], "Bearer ") || !h.c.Token.matches(strings.TrimSpace(auth[7:])) {
		fail(w, http.StatusUnauthorized, "unauthorized", "The admin token is missing or wrong.", "")
		return
	}
	parts := strings.Split(strings.TrimPrefix(path, "/"), "/")
	switch {
	case len(parts) == 1 && parts[0] == "capabilities":
		if r.Method != http.MethodGet {
			notAllowed(w, http.MethodGet)
			return
		}
		reply(w, http.StatusOK, h.capabilities())
	case len(parts) >= 3 && len(parts) <= 4 && parts[0] == "games":
		g := h.game(parts[1])
		if g == nil {
			notFound(w, "No game "+parts[1]+" here.")
			return
		}
		if parts[2] != "news" || g.Features.News == nil {
			notFound(w, g.Name+" has no "+parts[2]+" feature.")
			return
		}
		if len(parts) == 3 {
			h.newsList(w, r, g)
		} else {
			h.newsItem(w, r, g, parts[3])
		}
	default:
		notFound(w, "Not found.")
	}
}

func (h *handler) game(slug string) *Game {
	for i := range h.c.Games {
		if h.c.Games[i].Slug == slug && !h.c.Games[i].Features.empty() {
			return &h.c.Games[i]
		}
	}
	return nil
}

type capabilitiesGame struct {
	Slug     string         `json:"slug"`
	Name     string         `json:"name"`
	Platform string         `json:"platform"`
	Features map[string]any `json:"features"`
}

func (h *handler) capabilities() any {
	games := []capabilitiesGame{}
	for _, g := range h.c.Games {
		if g.Features.empty() {
			continue
		}
		entry := capabilitiesGame{Slug: g.Slug, Name: g.Name, Platform: g.Platform, Features: map[string]any{}}
		if g.Features.News != nil {
			entry.Features["news"] = g.Features.News.Descriptor()
		}
		games = append(games, entry)
	}
	return struct {
		Schema  string             `json:"schema"`
		Service string             `json:"service"`
		Games   []capabilitiesGame `json:"games"`
	}{"revival-admin/v1", h.c.Service, games}
}

func (h *handler) newsList(w http.ResponseWriter, r *http.Request, g *Game) {
	feature := g.Features.News
	switch r.Method {
	case http.MethodGet:
		items, err := feature.List()
		if err != nil {
			h.internal(w, g, "list", err)
			return
		}
		if items == nil {
			items = []NewsItem{}
		}
		reply(w, http.StatusOK, struct {
			Items []NewsItem `json:"items"`
		}{items})
	case http.MethodPost:
		if feature.Descriptor().Kind != KindPosts {
			notAllowed(w, http.MethodGet)
			return
		}
		actor, in, ok := h.write(w, r, true)
		if !ok {
			return
		}
		item, err := feature.Create(in, actor)
		if h.answer(w, g, err, "create") {
			h.logChange(actor, g, "create", item.ID)
			reply(w, http.StatusCreated, item)
		}
	default:
		notAllowed(w, http.MethodGet, http.MethodPost)
	}
}

func (h *handler) newsItem(w http.ResponseWriter, r *http.Request, g *Game, id string) {
	feature := g.Features.News
	d := feature.Descriptor()
	// A message of the day's ids are known: default and the locales.
	if d.Kind == KindMOTD && id != "default" && !slices.Contains(d.Locales, id) {
		notFound(w, g.Name+" has no message of the day "+id+".")
		return
	}
	switch r.Method {
	case http.MethodPut:
		actor, in, ok := h.write(w, r, true)
		if !ok {
			return
		}
		item, err := feature.Put(id, in, actor)
		if h.answer(w, g, err, "put") {
			h.logChange(actor, g, "put", item.ID)
			reply(w, http.StatusOK, item)
		}
	case http.MethodDelete:
		actor, _, ok := h.write(w, r, false)
		if !ok {
			return
		}
		if h.answer(w, g, feature.Delete(id), "delete") {
			h.logChange(actor, g, "delete", id)
			reply(w, http.StatusNoContent, nil)
		}
	default:
		notAllowed(w, http.MethodPut, http.MethodDelete)
	}
}

// write checks the actor and, if decode is set, reads and normalizes the body.
func (h *handler) write(w http.ResponseWriter, r *http.Request, decode bool) (string, NewsInput, bool) {
	var in NewsInput
	actor := strings.TrimSpace(r.Header.Get("X-Revival-Actor"))
	if actor == "" || utf8.RuneCountInString(actor) > 254 || !utf8.ValidString(actor) || strings.ContainsFunc(actor, unicode.IsControl) {
		fail(w, http.StatusBadRequest, "bad_request", "X-Revival-Actor must name the hub account making the change (up to 254 characters).", "")
		return "", in, false
	}
	if !decode {
		return actor, in, true
	}
	d := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxBody))
	d.DisallowUnknownFields()
	err := d.Decode(&in)
	if err == nil && d.Decode(&struct{}{}) != io.EOF {
		err = errors.New("data after the JSON object")
	}
	if err != nil {
		message := "The request body is not a valid JSON object for this call."
		if errors.As(err, new(*http.MaxBytesError)) {
			message = "The request body is over 64 KiB."
		}
		fail(w, http.StatusBadRequest, "bad_request", message, "")
		return "", in, false
	}
	in.Body = strings.TrimSpace(strings.ReplaceAll(in.Body, "\r\n", "\n"))
	return actor, in, true
}

// answer writes the reply for a feature's error and reports success.
func (h *handler) answer(w http.ResponseWriter, g *Game, err error, action string) bool {
	var invalid *Invalid
	switch {
	case err == nil:
		return true
	case errors.As(err, &invalid):
		fail(w, http.StatusUnprocessableEntity, "invalid", invalid.Message, invalid.Field)
	case errors.Is(err, ErrNotFound):
		notFound(w, "No such item.")
	case errors.Is(err, ErrNotAllowed):
		notAllowed(w, http.MethodGet)
	default:
		h.internal(w, g, action, err)
	}
	return false
}

func (h *handler) internal(w http.ResponseWriter, g *Game, action string, err error) {
	h.c.Log.Error("admin request failed", "game", g.Slug, "feature", "news", "action", action, "err", err)
	fail(w, http.StatusInternalServerError, "internal", "The service could not complete the request.", "")
}

// logChange records a write; message text is never logged.
func (h *handler) logChange(actor string, g *Game, action, id string) {
	h.c.Log.Info("admin change", "actor", actor, "game", g.Slug, "feature", "news", "action", action, "id", id)
}
