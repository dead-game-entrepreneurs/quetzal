package ttl25

import (
	"errors"
	"strings"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/admin"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
)

func TestMOTDLocaleThenDefaultThenWelcome(t *testing.T) {
	m := newMessageOfDay(nil, nil)
	if got := m.message("English"); got != defaultMOTD {
		t.Fatalf("empty store: %q", got)
	}
	put := func(id, body string) {
		t.Helper()
		if _, err := m.Put(id, admin.NewsInput{Body: body}, "editor"); err != nil {
			t.Fatal(err)
		}
	}
	put("default", "Fallback")
	put("french", "Bonjour")
	for locale, want := range map[string]string{"English": "Fallback", "FR_fr": "Bonjour", "fr-CA": "Bonjour", "German": "Fallback", "*": "Fallback", "": "Fallback"} {
		if got := m.message(locale); got != want {
			t.Fatalf("%q: %q, want %q", locale, got, want)
		}
	}
	// An edit applies to the next request, without a restart.
	put("default", "Updated\nGame night")
	if got := m.message("es"); got != "Updated\nGame night" {
		t.Fatal("edit not served", got)
	}
	if err := m.Delete("french"); err != nil {
		t.Fatal(err)
	}
	if got := m.message("French"); got != "Updated\nGame night" {
		t.Fatal("deleted locale did not fall back to default", got)
	}
	if err := m.Delete("default"); err != nil {
		t.Fatal(err)
	}
	if got := m.message("French"); got != defaultMOTD {
		t.Fatal("deleted default did not fall back to the welcome", got)
	}
	if err := m.Delete("default"); !errors.Is(err, admin.ErrNotFound) {
		t.Fatal("deleting a missing message", err)
	}
}

func TestMOTDListOrderAndIDs(t *testing.T) {
	m := newMessageOfDay(nil, nil)
	for _, id := range []string{"italian", "french", "default"} {
		if _, err := m.Put(id, admin.NewsInput{Body: id}, "editor"); err != nil {
			t.Fatal(err)
		}
	}
	items, err := m.List()
	if err != nil || len(items) != 3 || items[0].ID != "default" || items[1].ID != "french" || items[2].ID != "italian" {
		t.Fatalf("order %+v %v", items, err)
	}
	if items[0].Locale != "" || items[1].Locale != "french" || items[0].Published != nil || *items[0].UpdatedBy != "editor" {
		t.Fatalf("item fields %+v", items[0])
	}
	for _, id := range []string{"japanese", "English", "en", ""} {
		if _, err := m.Put(id, admin.NewsInput{Body: "x"}, "editor"); !errors.Is(err, admin.ErrNotFound) {
			t.Fatalf("id %q: %v", id, err)
		}
	}
	if _, err := m.Create(admin.NewsInput{Body: "x"}, "editor"); !errors.Is(err, admin.ErrNotAllowed) {
		t.Fatal("POST on a message of the day", err)
	}
}

func TestMOTDValidation(t *testing.T) {
	m := newMessageOfDay(nil, nil)
	date, french := "2026-12-12", "french"
	for _, c := range []struct {
		in    admin.NewsInput
		field string
	}{
		{admin.NewsInput{Body: ""}, "body"},
		{admin.NewsInput{Body: strings.Repeat("x", 1025)}, "body"},
		{admin.NewsInput{Body: strings.Repeat("é", 513)}, "body"}, // 1026 bytes
		{admin.NewsInput{Body: "bell\a"}, "body"},
		{admin.NewsInput{Body: "nul\x00"}, "body"},
		{admin.NewsInput{Body: "ok", Published: &date}, "published"},
		{admin.NewsInput{Body: "ok", Locale: &french}, "locale"},
	} {
		_, err := m.Put("default", c.in, "editor")
		var invalid *admin.Invalid
		if !errors.As(err, &invalid) || invalid.Field != c.field || invalid.Message == "" {
			t.Fatalf("%q: %v", c.in.Body, err)
		}
	}
	empty := ""
	for _, body := range []string{strings.Repeat("x", 1024), "Line one\r\nLine\ttwo", "Größe"} {
		if _, err := m.Put("default", admin.NewsInput{Body: body, Locale: &empty}, "editor"); err != nil {
			t.Fatalf("valid message refused: %v", err)
		}
	}
	if d := m.Descriptor(); d.Kind != admin.KindMOTD || d.Body.Max != 1024 || len(d.Locales) != 5 || d.Headline != nil {
		t.Fatalf("descriptor %+v", d)
	}
}

func TestCommunityMOTDReturnsSDKString(t *testing.T) {
	f := newCommunityFixture(t)
	b := communityCall(t, f.c, f.pa, f.a.PID, 38, ddl.AppendString(nil, "English"))
	r := ddl.NewReader(b)
	if r.String(255) != defaultMOTD || !r.Done() {
		t.Fatal("invalid MOTD reply")
	}
}
