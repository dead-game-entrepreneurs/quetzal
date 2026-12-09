package ttl25_test

import (
	"strconv"
	"strings"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/games/ttl25"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/quazaltest"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

// The ttl1-3.quazal.net alternates are full auth endpoints that hand out the
// same secure endpoint and tickets.
func TestAlternateAuthEndpointsShareTickets(t *testing.T) {
	dir := t.TempDir()
	quazaltest.Accounts(t, dir, "alpha")
	def, err := ttl25.DefinitionOn(quazaltest.Discard(), quazaltest.Loopback, storage.Dir(dir), quazaltest.Key(), nil, make([]int, len(ttl25.Ports)))
	if err != nil {
		t.Fatal(err)
	}
	addresses := quazaltest.Start(t, def)
	if len(addresses) != 5 {
		t.Fatalf("%d endpoints", len(addresses))
	}
	transport := quazaltest.Transport{Seed: ttl25.ChecksumSeed, Payload: "plain"}
	for i, auth := range addresses[2:] {
		pid, ticket, url := quazaltest.Login(t, auth, transport, "alpha", quazaltest.Password("alpha"))
		if !strings.Contains(url, ";port="+strconv.Itoa(int(addresses[1].Port()))+";") {
			t.Fatalf("alternate %d advertised %q", i, url)
		}
		c := quazaltest.Secure(t, addresses[1], transport, pid, ticket, uint32(20+i))
		c.Register()
	}
}
