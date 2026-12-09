package ttl25

import (
	"encoding/binary"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
)

func TestMatchmakingExtensionQueriesAndParticipationCleanup(t *testing.T) {
	f := newCommunityFixture(t)
	s := f.c.sessions
	hostURL := "prudps:/address=127.0.0.1;port=40000;stream=3;sid=15;PID=1000;CID=1;type=2;RVCID=1"
	guestURL := "prudps:/address=127.0.0.1;port=40001;stream=3;sid=15;PID=1001;CID=2;type=2"
	s.registered(f.pa, f.a.PID, hostURL)
	s.registered(f.pb, f.b.PID, guestURL)
	input := sessionArgs("Extension Room", 0)
	b, err := s.register(f.pa, f.a.PID, input)
	if err != nil {
		t.Fatal(err)
	}
	gid := binary.LittleEndian.Uint32(b)
	for _, who := range []struct {
		host bool
		pid  uint32
	}{{true, f.a.PID}, {false, f.b.PID}} {
		peer := f.pa
		if !who.host {
			peer = f.pb
		}
		b, err = s.lobby(peer, who.pid, rmc.Request{Method: 11, Args: ddl.AppendString(ddl.AppendU32(nil, gid), "joined")})
		if err != nil || len(b) != 1 || b[0] != 1 {
			t.Fatal("participate", err)
		}
	}
	b, err = s.lobby(f.pa, f.a.PID, rmc.Request{Method: 26, Args: ddl.AppendString(ddl.AppendU32(nil, gid), hostURL)})
	if err != nil || b[0] != 1 {
		t.Fatal("publish", err)
	}
	query := append(ddl.AppendU32(nil, gid), 1)
	b, err = s.extension(f.pb, f.b.PID, rmc.Request{Method: 2, Args: query})
	r := ddl.NewReader(b)
	if err != nil || r.U32() != 2 || r.U32() != f.a.PID || r.U32() != f.b.PID || !r.Done() {
		t.Fatal("extension PID list", err)
	}
	b, err = s.extension(f.pb, f.b.PID, rmc.Request{Method: 3, Args: query})
	r = ddl.NewReader(b)
	if err != nil || r.U32() != 2 {
		t.Fatal("extension details count", err)
	}
	for _, pid := range []uint32{f.a.PID, f.b.PID} {
		if r.U32() != pid || r.String(255) != f.c.accountName(pid) || r.String(255) != "joined" {
			t.Fatal("extension participant fields")
		}
	}
	if !r.Done() {
		t.Fatal("extension participant tail")
	}
	ids := ddl.AppendU32(ddl.AppendU32(ddl.AppendU32(ddl.AppendU32(nil, 3), gid), 99999), gid)
	b, err = s.extension(f.pb, f.b.PID, rmc.Request{Method: 4, Args: ids})
	r = ddl.NewReader(b)
	if err != nil || r.U32() != 1 || r.U32() != gid || r.U32() != 2 || r.String(255) != hostURL || r.String(255) != nativeStationURL(guestURL) || !r.Done() {
		t.Fatal("grouped URL wire layout", err)
	}
	for _, m := range []uint32{2, 3} {
		if _, err := s.extension(f.pb, f.b.PID, rmc.Request{Method: m, Args: append(ddl.AppendU32(nil, gid), 2)}); err == nil {
			t.Fatal("invalid extension bool")
		}
		if _, err := s.extension(f.pb, f.b.PID, rmc.Request{Method: m, Args: append(append([]byte(nil), query...), 0)}); err == nil {
			t.Fatal("extension trailing input")
		}
	}
	leave := ddl.AppendString(ddl.AppendU32(nil, gid), "Ending session participation")
	b, err = s.extension(f.pb, f.a.PID, rmc.Request{Method: 1, Args: leave})
	if err != nil || b[0] != 0 {
		t.Fatal("other connection removed host", err)
	}
	b, err = s.extension(f.pb, f.b.PID, rmc.Request{Method: 1, Args: leave})
	if err != nil || b[0] != 1 || len(s.rooms[gid].members) != 1 || s.rooms[gid].fields["totalConnectedPlayers"] != "1" {
		t.Fatal("guest participation not removed", err)
	}
	b, err = s.extension(f.pa, f.a.PID, rmc.Request{Method: 1, Args: leave})
	if err != nil || b[0] != 1 || len(s.rooms) != 0 {
		t.Fatal("host ending participation retained room", err)
	}
	b, err = s.register(f.pa, f.a.PID, input)
	if err != nil || binary.LittleEndian.Uint32(b) == gid {
		t.Fatal("recreated native room reused stale listing", err)
	}
	if _, err = s.extension(f.pa, f.a.PID, rmc.Request{Method: 4, Args: append(ids, 0)}); err == nil {
		t.Fatal("grouped URL trailing input")
	}
}
