package ttl25

import (
	"bytes"
	"encoding/binary"
	"fmt"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
)

func TestLobbyParticipationHostURLsInvitationsAndCleanup(t *testing.T) {
	f := newCommunityFixture(t)
	s := f.c.sessions
	url := func(pid uint32, port int) string {
		return fmt.Sprintf("prudps:/address=127.0.0.1;port=%d;stream=3;sid=15;PID=%d;CID=1;type=2", port, pid)
	}
	s.registered(f.pa, f.a.PID, url(f.a.PID, 40000))
	s.registered(f.pb, f.b.PID, url(f.b.PID, 40001))
	b, err := s.register(f.pa, f.a.PID, sessionArgs("Private", 1))
	if err != nil {
		t.Fatal(err)
	}
	gid := binary.LittleEndian.Uint32(b)
	op := func(pid uint32, method uint32, args []byte) []byte {
		t.Helper()
		peer := f.pa
		if pid == f.b.PID {
			peer = f.pb
		}
		b, err := s.operation(peer, pid, rmc.Request{Protocol: 21, Method: method, Args: args})
		if err != nil {
			t.Fatalf("lobby %d: %v", method, err)
		}
		return b
	}
	wantBool(t, op(f.a.PID, 11, ddl.AppendString(ddl.AppendU32(nil, gid), "")), true)
	wantBool(t, op(f.b.PID, 11, ddl.AppendString(ddl.AppendU32(nil, gid), "")), false)
	invite := ddl.AppendU32(ddl.AppendU32(ddl.AppendU32(nil, gid), 1), f.b.PID)
	invite = ddl.AppendString(invite, "")
	wantBool(t, op(f.a.PID, 5, invite), true)
	b = op(f.b.PID, 24, append(ddl.AppendU32(nil, 0), ddl.AppendU32(nil, 25)...))
	r := ddl.NewReader(b)
	if r.U32() != 1 || r.String(255) != "TTLSession" {
		t.Fatal("invited gathering list")
	}
	wantBool(t, op(f.b.PID, 6, ddl.AppendString(ddl.AppendU32(nil, gid), "")), true)
	wantBool(t, op(f.b.PID, 26, ddl.AppendString(ddl.AppendU32(nil, gid), url(f.b.PID, 40001))), false)
	hostURL := url(f.a.PID, 40000) + ";RVCID=1"
	wantBool(t, op(f.a.PID, 26, ddl.AppendString(ddl.AppendU32(nil, gid), hostURL)), true)
	r = ddl.NewReader(op(f.b.PID, 28, ddl.AppendU32(nil, gid)))
	if !r.Bool() || r.String(512) != hostURL || !r.Done() {
		t.Fatal("host URL reply")
	}
	r = ddl.NewReader(op(f.b.PID, 13, ddl.AppendU32(nil, gid)))
	if r.U32() != 2 || r.U32() != f.a.PID || r.U32() != f.b.PID || !r.Done() {
		t.Fatal("participants")
	}
	r = ddl.NewReader(op(f.b.PID, 15, ddl.AppendU32(nil, gid)))
	if r.U32() != 2 || r.U32() != f.a.PID || r.String(255) != "Alice" || r.String(255) != "" || r.U32() != f.b.PID || r.String(255) != "Bob" || r.String(255) != "" || !r.Done() {
		t.Fatal("detailed participants")
	}
	// Hosts only receive an ID on registration, so updates may retain zero owner fields.
	update := sessionArgs("Private updated", 1)
	binary.LittleEndian.PutUint32(update[21:], gid)
	wantBool(t, op(f.a.PID, 4, update), true)
	updated := s.rooms[gid].data.Payload
	if binary.LittleEndian.Uint32(updated[8:]) != f.a.PID || binary.LittleEndian.Uint32(updated[12:]) != f.a.PID {
		t.Fatal("update lost authenticated owner/host")
	}
	if s.rooms[gid].fields["totalConnectedPlayers"] != "1" || binary.LittleEndian.Uint32(updated[len(updated)-13:]) != 1 {
		t.Fatal("native host count overwritten by stale backend memberships")
	}
	wantBool(t, op(f.b.PID, 4, update), false)
	wantBool(t, op(f.b.PID, 12, ddl.AppendString(ddl.AppendU32(nil, gid), "")), true)
	s.disconnect(f.pa, f.a.PID)
	if len(s.rooms) != 0 || len(s.invites) != 0 {
		t.Fatal("host disconnect left lobby state")
	}
}

func TestRoundSchemaAndURLIdentityValidation(t *testing.T) {
	f := newCommunityFixture(t)
	var body []byte
	for range 8 {
		body = ddl.AppendU32(body, 0)
	}
	body = ddl.AppendString(body, "")
	body = append(body, 0)
	for _, v := range []uint32{13, 0, 240} {
		body = ddl.AppendU32(body, v)
	}
	body = ddl.AppendString(body, "Test Level")
	body = ddl.AppendU32(body, 1)
	args := ddl.AppendAny(nil, ddl.AnyData{Type: "TTLRound", Payload: append(ddl.AppendU32(nil, uint32(len(body))), body...)})
	b, err := f.c.sessions.register(f.pa, f.a.PID, args)
	if err != nil || len(b) != 4 {
		t.Fatal("round registration", err)
	}
	gid := binary.LittleEndian.Uint32(b)
	b, err = f.c.sessions.lobby(f.pa, f.a.PID, rmc.Request{Method: 11, Args: ddl.AppendString(ddl.AppendU32(nil, gid), "")})
	if err != nil || !bytes.Equal(b, []byte{1}) {
		t.Fatal("round participation", err)
	}
	for _, url := range []string{
		"http://example.com", "prudps:/address=127.0.0.1;port=1;PID=1001",
		"prudps:/address=0.0.0.0;port=1;PID=1000", "prudps:/address=127.0.0.1;port=0;PID=1000",
		"prudps:/address=127.0.0.1;port=1;PID=1000;PID=1000",
	} {
		if validSessionURL(url, f.a.PID) {
			t.Fatal("invalid URL accepted")
		}
	}
}
