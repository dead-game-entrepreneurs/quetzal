package ttl25_test

import (
	"net/netip"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/games/ttl25"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/quazaltest"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

// definition builds 25 to Life on ephemeral ports, without a deployment's
// MOTD file.
func definition(t *testing.T, logs *quazaltest.Logs, dir string) []netip.AddrPort {
	t.Helper()
	t.Setenv("QUETZAL_TTL_MOTD_FILE", "")
	log := quazaltest.Discard()
	if logs != nil {
		log = logs.Logger()
	}
	def, err := ttl25.DefinitionOn(log, quazaltest.Loopback, storage.Dir(dir), quazaltest.Key(), nil, make([]int, len(ttl25.Ports)))
	if err != nil {
		t.Fatal(err)
	}
	return quazaltest.Start(t, def)
}

// The ttl1-3.quazal.net alternates are full auth endpoints that hand out the
// same secure endpoint and tickets.
func TestAlternateAuthEndpointsShareTickets(t *testing.T) {
	dir := t.TempDir()
	quazaltest.Accounts(t, dir, "alpha")
	addresses := definition(t, nil, dir)
	if len(addresses) != 5 {
		t.Fatalf("%d endpoints", len(addresses))
	}
	transport := quazaltest.Transport{Seed: ttl25.ChecksumSeed, Payload: "plain"}
	for i, auth := range addresses[2:] {
		pid, ticket, url := quazaltest.Login(t, auth, transport, "alpha", quazaltest.Password("alpha"))
		secure, err := ddl.ParseStationURL(url)
		if err != nil || secure.Address != addresses[1] {
			t.Fatalf("alternate %d advertised %q (%v)", i, url, err)
		}
		c := quazaltest.Secure(t, secure.Address, transport, pid, ticket, uint32(20+i))
		c.Register()
	}
}
