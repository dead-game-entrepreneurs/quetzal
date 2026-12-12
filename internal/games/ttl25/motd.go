package ttl25

import (
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"unicode/utf8"

	"github.com/dead-game-entrepreneurs/quetzal/internal/admin"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

// defaultMOTD is shown when no message is stored for the player's locale or
// as the default.
const defaultMOTD = "Welcome to Quetzal. Have fun!"

// motdMaxBytes is the longest message 101/38 sends (docs/games/25tolife/rankings.md).
const motdMaxBytes = 1024

// motdLocales are the locale keys a message can be stored for, besides "default".
var motdLocales = []string{"english", "french", "german", "spanish", "italian"}

// messageOfDay is 25 to Life's news feature: one message per locale key,
// edited through the admin API and read from storage on every 101/38 call.
type messageOfDay struct {
	store storage.News
	log   *slog.Logger
}

func newMessageOfDay(store storage.News, log *slog.Logger) *messageOfDay {
	if store == nil {
		store = storage.NewMemoryNews()
	}
	if log == nil {
		log = slog.Default()
	}
	return &messageOfDay{store: store, log: log}
}

// localeKey maps a client locale ("English", "en-US", "fr_FR") to a locale key.
func localeKey(locale string) string {
	key := strings.ToLower(strings.TrimSpace(locale))
	first := strings.FieldsFunc(key, func(r rune) bool { return r == '-' || r == '_' })
	if len(first) > 0 {
		key = first[0]
	}
	switch key {
	case "en":
		return "english"
	case "fr":
		return "french"
	case "de":
		return "german"
	case "es":
		return "spanish"
	case "it":
		return "italian"
	case "*":
		return "default"
	}
	return key
}

// message is the player's locale's message, else the default one, else the
// built-in welcome. A storage failure also falls back to the welcome.
func (m *messageOfDay) message(locale string) string {
	if m == nil {
		return defaultMOTD
	}
	items, err := m.store.List()
	if err != nil {
		m.log.Warn("motd read failed", "err", err)
		return defaultMOTD
	}
	byID := map[string]string{}
	for _, item := range items {
		byID[item.ID] = item.Body
	}
	if key := localeKey(locale); slices.Contains(motdLocales, key) {
		if body, ok := byID[key]; ok {
			return body
		}
	}
	if body, ok := byID["default"]; ok {
		return body
	}
	return defaultMOTD
}

// Descriptor is the news entry in GET /api/admin/v1/capabilities.
func (m *messageOfDay) Descriptor() admin.NewsDescriptor {
	return admin.NewsDescriptor{Kind: admin.KindMOTD, Locales: slices.Clone(motdLocales), MaxItems: 1,
		Body: admin.BodyRules{Max: motdMaxBytes, Charset: "utf-8", Multiline: true}, Shown: 1,
		Help: "Shown on the online menu. Players see the text for their console's language, or the default."}
}

// List returns default first, then motdLocales order.
func (m *messageOfDay) List() ([]admin.NewsItem, error) {
	items, err := m.store.List()
	if err != nil {
		return nil, err
	}
	order := append([]string{"default"}, motdLocales...)
	list := []admin.NewsItem{}
	for _, id := range order {
		for _, item := range items {
			if item.ID == id {
				list = append(list, admin.ItemOf(item))
			}
		}
	}
	return list, nil
}

func (m *messageOfDay) Create(admin.NewsInput, string) (admin.NewsItem, error) {
	return admin.NewsItem{}, admin.ErrNotAllowed
}

// motdLocale is the item locale for an id: "" for default.
func motdLocale(id string) (string, bool) {
	if id == "default" {
		return "", true
	}
	return id, slices.Contains(motdLocales, id)
}

func (m *messageOfDay) Put(id string, in admin.NewsInput, actor string) (admin.NewsItem, error) {
	locale, ok := motdLocale(id)
	if !ok {
		return admin.NewsItem{}, admin.ErrNotFound
	}
	if in.Published != nil {
		return admin.NewsItem{}, &admin.Invalid{Field: "published", Message: "25 to Life shows no date with its message of the day."}
	}
	if in.Locale != nil && *in.Locale != locale {
		return admin.NewsItem{}, &admin.Invalid{Field: "locale", Message: fmt.Sprintf("The message %s has locale %q.", id, locale)}
	}
	if problem := validateMOTD(in.Body); problem != "" {
		return admin.NewsItem{}, &admin.Invalid{Field: "body", Message: problem}
	}
	item, err := m.store.Put(storage.NewsItem{ID: id, Locale: locale, Body: in.Body, UpdatedBy: actor})
	if err != nil {
		return admin.NewsItem{}, err
	}
	return admin.ItemOf(item), nil
}

func (m *messageOfDay) Delete(id string) error {
	if _, ok := motdLocale(id); !ok {
		return admin.ErrNotFound
	}
	found, err := m.store.Delete(id)
	if err == nil && !found {
		err = admin.ErrNotFound
	}
	return err
}

// validateMOTD returns why the game cannot send body, or "".
func validateMOTD(body string) string {
	switch {
	case body == "":
		return "The message is empty."
	case !utf8.ValidString(body):
		return "The message is not valid UTF-8."
	case len(body) > motdMaxBytes:
		return fmt.Sprintf("The message is %d bytes in UTF-8; 25 to Life takes at most %d.", len(body), motdMaxBytes)
	}
	for _, r := range body {
		if r < 32 && r != '\n' && r != '\r' && r != '\t' {
			return "The message contains a control character; only line breaks and tabs are allowed."
		}
	}
	return ""
}
