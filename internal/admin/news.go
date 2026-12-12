package admin

import (
	"errors"
	"fmt"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

// News is a title's news feature: its module owns the descriptor, the rules
// and how the game reads the items; this package only routes, checks the
// token and actor, and logs.
type News interface {
	Descriptor() NewsDescriptor
	// List returns the items in the contract's order.
	List() ([]NewsItem, error)
	// Create adds a post; only called when the kind is "posts".
	Create(in NewsInput, actor string) (NewsItem, error)
	// Put creates or replaces item id. Errors: ErrNotFound, *Invalid.
	Put(id string, in NewsInput, actor string) (NewsItem, error)
	// Delete removes item id; ErrNotFound if there is none.
	Delete(id string) error
}

// NewsDescriptor is a title's entry under features.news in /capabilities.
type NewsDescriptor struct {
	Kind     string    `json:"kind"` // KindMOTD or KindPosts
	Locales  []string  `json:"locales"`
	MaxItems int       `json:"max_items"`
	Dated    bool      `json:"dated"`
	Headline *Headline `json:"headline"`
	Body     BodyRules `json:"body"`
	Shown    int       `json:"shown"`
	Help     string    `json:"help"`
}

// The news kinds.
const (
	KindMOTD  = "motd"
	KindPosts = "posts"
)

// Headline is set when the game shows a headline cut from the body's first line.
type Headline struct {
	Source string `json:"source"`
	Max    int    `json:"max"`
}

// BodyRules describe the text a game can show.
type BodyRules struct {
	Max       int    `json:"max"`
	Charset   string `json:"charset"`
	Multiline bool   `json:"multiline"`
}

// NewsItem is an item as the API returns it.
type NewsItem struct {
	ID        string  `json:"id"`
	Locale    string  `json:"locale"`
	Published *string `json:"published"`
	Body      string  `json:"body"`
	UpdatedAt string  `json:"updated_at"`
	UpdatedBy *string `json:"updated_by"`
}

// NewsInput is a POST or PUT body. Body is already normalized: "\r\n" became
// "\n" and surrounding whitespace is trimmed.
type NewsInput struct {
	Published *string `json:"published"`
	Locale    *string `json:"locale"`
	Body      string  `json:"body"`
}

// ItemOf converts a stored item to the API's form.
func ItemOf(s storage.NewsItem) NewsItem {
	item := NewsItem{ID: s.ID, Locale: s.Locale, Body: s.Body, UpdatedAt: s.UpdatedAt.UTC().Format(time.RFC3339)}
	if !s.Published.IsZero() {
		day := s.Published.Format(time.DateOnly)
		item.Published = &day
	}
	if s.UpdatedBy != "" {
		by := s.UpdatedBy
		item.UpdatedBy = &by
	}
	return item
}

// ErrNotFound answers 404: no such item.
var ErrNotFound = errors.New("admin: not found")

// ErrNotAllowed answers 405: the feature does not support the call.
var ErrNotAllowed = errors.New("admin: not allowed")

// Invalid answers 422: the game's rules reject a value. Message is shown to
// the admin as is.
type Invalid struct {
	Field, Message string
}

func (e *Invalid) Error() string { return fmt.Sprintf("admin: invalid %s: %s", e.Field, e.Message) }
