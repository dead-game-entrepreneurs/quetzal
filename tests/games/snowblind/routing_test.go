package snowblind_test

import (
	"net/netip"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/games/snowblind"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/quazaltest"
)

// TestRouting pins which service answers each RMC protocol/method for an
// auth connection, a registered guest and a registered named account.
func TestRouting(t *testing.T) {
	logs := &quazaltest.Logs{}
	dir := t.TempDir()
	quazaltest.Accounts(t, dir, "alpha", "bravo")
	transport := quazaltest.Transport{Seed: 0x02, Payload: "plain", ImplicitSize: true}
	c := snowblind.DefaultConfig()
	c.Bind, c.PublicIP, c.StateDir = quazaltest.Loopback, quazaltest.Loopback, dir
	c.AuthPort, c.SecurePort = 0, 0
	def, err := snowblind.Definition(logs.Logger(), c, quazaltest.Key())
	if err != nil {
		t.Fatal(err)
	}
	addresses := quazaltest.Start(t, def)
	endpoints := [2]netip.AddrPort{addresses[0], addresses[1]}
	quazaltest.Golden(t, "routing", quazaltest.Matrix(t, logs, endpoints, transport, quazaltest.GuestName, quazaltest.GuestPassword))
}
