package shared_test

import (
	"net/netip"
	"path/filepath"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/games/commandos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/snowblind"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/quazaltest"
)

// One account, one password and one PID serve every title; each title still
// applies its own name rule.
func TestOneAccountLogsIntoEveryTitle(t *testing.T) {
	root := t.TempDir()
	store, err := accounts.OpenGlobal(filepath.Join(root, "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	ace, err := store.Create("Ace", kerberos.InitialKey([]byte("ace secret")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create("Ace Bee", kerberos.InitialKey([]byte("spaced secret"))); err != nil {
		t.Fatal(err)
	}
	cc := commandos.DefaultConfig()
	cc.Bind, cc.PublicIP, cc.StateDir, cc.Accounts = quazaltest.Loopback, quazaltest.Loopback, filepath.Join(root, "tenants", "commandos"), store
	cc.AuthPort, cc.SecurePort, cc.RelayMode = 0, 0, "direct"
	csDef, err := commandos.Definition(quazaltest.Discard(), cc, quazaltest.Key())
	if err != nil {
		t.Fatal(err)
	}
	c := snowblind.DefaultConfig()
	c.Bind, c.PublicIP, c.StateDir, c.Accounts = quazaltest.Loopback, quazaltest.Loopback, filepath.Join(root, "tenants", "snowblind"), store
	c.AuthPort, c.SecurePort, c.RelayMode = 0, 0, "direct"
	sbDef, err := snowblind.Definition(quazaltest.Discard(), c, quazaltest.Key())
	if err != nil {
		t.Fatal(err)
	}
	csAddr, sbAddr := quazaltest.Start(t, csDef), quazaltest.Start(t, sbDef)
	csTransport := quazaltest.Transport{Seed: commandos.ChecksumSeed, Payload: "plain"}
	sbTransport := quazaltest.Transport{Seed: snowblind.ChecksumSeed, Payload: "plain", ImplicitSize: true}

	for _, title := range []struct {
		addr []netip.AddrPort
		tr   quazaltest.Transport
	}{{csAddr, csTransport}, {sbAddr, sbTransport}} {
		pid, ticket, _ := quazaltest.Login(t, title.addr[0], title.tr, "ace", "ace secret")
		if pid != ace.PID {
			t.Fatalf("PID %d, want %d", pid, ace.PID)
		}
		quazaltest.Secure(t, title.addr[1], title.tr, pid, ticket, 9).Register()
	}
	// WCC's rule allows inner spaces (internal/games/wcc covers its login);
	// the shared store keeps such names, and other titles refuse them.
	auth, _ := quazaltest.Dial(t, sbAddr[0], sbTransport, nil)
	if reply := auth.Call(10, 1, quazaltest.Args(t, func(w *ddl.Writer) { w.String("Ace Bee") })); reply.Success {
		t.Fatalf("Snowblind accepted a name its rule forbids: %+v", reply)
	}
}
