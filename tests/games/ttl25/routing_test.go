package ttl25_test

import (
	"net/netip"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/games/ttl25"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/quazaltest"
)

// TestRouting pins which service answers each RMC protocol/method for an
// auth connection, a registered guest and a registered named account.
func TestRouting(t *testing.T) {
	logs := &quazaltest.Logs{}
	dir := t.TempDir()
	quazaltest.Accounts(t, dir, "alpha", "bravo")
	transport := quazaltest.Transport{Seed: 0xff, Payload: "plain"}
	addresses := definition(t, logs, dir)
	endpoints := [2]netip.AddrPort{addresses[0], addresses[1]}
	quazaltest.Golden(t, "routing", quazaltest.Matrix(t, logs, endpoints, transport, quazaltest.GuestName, quazaltest.GuestPassword))
}

// MatchMaking 21/1 with a TTLSession gathering creates a room; any other
// type falls through to the Nonladder Ranking gathering, which the empty
// request in the golden covers.
func TestRegisterGatheringCreatesASession(t *testing.T) {
	dir := t.TempDir()
	quazaltest.Accounts(t, dir, "alpha")
	addresses := definition(t, nil, dir)
	transport := quazaltest.Transport{Seed: ttl25.ChecksumSeed, Payload: "plain"}
	player, _ := quazaltest.Player(t, [2]netip.AddrPort{addresses[0], addresses[1]}, transport, "alpha", quazaltest.Password("alpha"), 9)
	// Gathering header, host name and level, the session's numeric settings
	// and its nine flags (see readNewSession).
	var body []byte
	for _, v := range []uint32{0, 0, 0, 1 | 16<<16, 7, 0, 16, 0} {
		body = ddl.AppendU32(body, v)
	}
	body = ddl.AppendString(body, "alpha")
	body = ddl.AppendString(body, "Test Level")
	for _, v := range []uint32{13, 0, 240, 50, 0, 0, 16, 0, 1} {
		body = ddl.AppendU32(body, v)
	}
	body = append(body, 0, 0, 0, 0, 0, 0, 0, 1, 0)
	args := ddl.AppendAny(nil, ddl.AnyData{Type: "TTLSession", Payload: append(ddl.AppendU32(nil, uint32(len(body))), body...)})
	r := ddl.NewReader(player.OK(21, 1, args))
	if id := r.U32(); id == 0 || !r.Done() {
		t.Fatalf("session ID %d", id)
	}
}
