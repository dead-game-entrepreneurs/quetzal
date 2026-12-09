package ttl25

import (
	"bytes"
	"path/filepath"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

func TestNoClanReplyMatchesRetailDecoder(t *testing.T) {
	b, err := socialBootstrap(rmc.Request{Protocol: 101, Method: 17})
	if err != nil {
		t.Fatal(err)
	}
	r := ddl.NewReader(b)
	if r.U32() != 0 || r.U32() != 0 || r.String(255) != "" || r.String(255) != "" {
		t.Fatal("status/clan identity")
	}
	for range 4 {
		if r.U32() != 0 {
			t.Fatal("clan statistics")
		}
	}
	if r.String(255) != "" || r.U32() != 0 || r.String(255) != "" || r.String(255) != "" {
		t.Fatal("leader/member identity")
	}
	if !bytes.Equal(r.Raw(3), []byte{0, 0, 0}) || r.U32() != 0 || !bytes.Equal(r.Raw(2), []byte{0, 0}) || !r.Done() {
		t.Fatal("member flags/gatherings or unexpected fields")
	}
	if len(b) != 52 {
		t.Fatalf("concrete decoder consumes 52 bytes, got %d", len(b))
	}
}

func TestTextFilterUsesAcceptedPolarity(t *testing.T) {
	for _, tt := range []struct {
		text     string
		accepted byte
	}{
		{"Test Room", 1}, {"", 0}, {"   ", 0}, {"bad\nname", 0}, {"bad\x7fname", 0},
	} {
		got, err := socialBootstrap(rmc.Request{Protocol: 101, Method: 10, Args: ddl.AppendString(nil, tt.text)})
		if err != nil || !bytes.Equal(got, []byte{tt.accepted}) {
			t.Fatalf("filter polarity: %x %v", got, err)
		}
	}
	for _, args := range [][]byte{{}, {3, 0, 'a'}, append(ddl.AppendString(nil, "Room"), 0)} {
		if _, err := socialBootstrap(rmc.Request{Protocol: 101, Method: 10, Args: args}); err == nil {
			t.Fatal("accepted malformed filter request")
		}
	}
}

func TestInitialBrowseReturnsNoPlayableSessions(t *testing.T) {
	for _, query := range []string{
		"WHERE Gatherings.type = 'TTLSession' AND TTLSessions.isPrivate = 0",
		"WHERE Gatherings.type = 'TTLSession' AND TTLSessions.isPrivate = 0 AND TTLSessions.gameType = 2",
	} {
		args := ddl.AppendString(nil, query)
		args = ddl.AppendU32(args, 0)
		args = ddl.AppendU32(args, 25)
		got, err := newSessions().search(args)
		if err != nil || !bytes.Equal(got, []byte{0, 0, 0, 0}) {
			t.Fatalf("initial browse: %x %v", got, err)
		}
		for n := 0; n < len(args); n++ {
			if _, err := newSessions().search(args[:n]); err == nil {
				t.Fatalf("accepted truncated query %d", n)
			}
		}
	}
	s, err := openRanking(storage.File(filepath.Join(t.TempDir(), "ranking.json")))
	if err != nil {
		t.Fatal(err)
	}
	got, err := s.handle(1000, rmc.Request{Protocol: 21, Method: 24, Args: append(ddl.AppendU32(nil, 0), ddl.AppendU32(nil, 25)...)})
	if err != nil || !bytes.Equal(got, []byte{0, 0, 0, 0}) {
		t.Fatal("empty gathering invitations", err)
	}
}

func TestInitialSocialAndStatsReads(t *testing.T) {
	for _, request := range []rmc.Request{
		{Protocol: 101, Method: 5, Args: ddl.AppendU32(nil, 25)},
		{Protocol: 101, Method: 6, Args: append(ddl.AppendU32(nil, 1), ddl.AppendU32(nil, 1000)...)},
		{Protocol: 101, Method: 7, Args: append(ddl.AppendU32(nil, 1000), ddl.AppendU32(nil, 25)...)},
		{Protocol: 101, Method: 16, Args: ddl.AppendString(nil, "en-US")},
	} {
		got, err := socialBootstrap(request)
		if err != nil || !bytes.Equal(got, []byte{0, 0, 0, 0}) {
			t.Fatalf("initial read %d: %x %v", request.Method, got, err)
		}
	}
	got, err := socialBootstrap(rmc.Request{Protocol: 101, Method: 8})
	if err != nil || !bytes.Equal(got, make([]byte, 12)) {
		t.Fatal("empty alert lists", err)
	}
	got, err = socialBootstrap(rmc.Request{Protocol: 101, Method: 38, Args: ddl.AppendString(nil, "English")})
	if err != nil || !bytes.Equal(got, ddl.AppendString(nil, "")) {
		t.Fatal("empty MOTD", err)
	}
}
func TestSocialBootstrapOnlyAcceptsVerifiedQueries(t *testing.T) {
	b, err := socialBootstrap(rmc.Request{Protocol: 101, Method: 6, Args: []byte{0, 0, 0, 0}})
	if err != nil || !bytes.Equal(b, []byte{0, 0, 0, 0}) {
		t.Fatal("empty player list", err)
	}
	for _, request := range []rmc.Request{
		{Protocol: 101, Method: 17, Args: []byte{0}},
		{Protocol: 101, Method: 6},
		{Protocol: 101, Method: 6, Args: []byte{1, 0, 0, 0}},
		{Protocol: 101, Method: 6, Args: []byte{0, 0, 0, 0, 0}},
		{Protocol: 101, Method: 18},
		{Protocol: 25, Method: 17},
	} {
		if _, err := socialBootstrap(request); err == nil {
			t.Fatalf("accepted unsupported query %+v", request)
		}
	}
}
