package ttl25_test

import (
	"net/netip"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/games/ttl25"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/quazaltest"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

// TestRouting pins which service answers each RMC protocol/method for an
// auth connection, a registered guest and a registered named account.
func TestRouting(t *testing.T) {
	logs := &quazaltest.Logs{}
	dir := t.TempDir()
	quazaltest.Accounts(t, dir, "alpha", "bravo")
	transport := quazaltest.Transport{Seed: 0xff, Payload: "plain"}
	def, err := ttl25.DefinitionOn(logs.Logger(), quazaltest.Loopback, storage.Dir(dir), quazaltest.Key(), nil, make([]int, len(ttl25.Ports)))
	if err != nil {
		t.Fatal(err)
	}
	addresses := quazaltest.Start(t, def)
	endpoints := [2]netip.AddrPort{addresses[0], addresses[1]}
	quazaltest.Golden(t, "routing", quazaltest.Matrix(t, logs, endpoints, transport, quazaltest.GuestName, quazaltest.GuestPassword))
}
