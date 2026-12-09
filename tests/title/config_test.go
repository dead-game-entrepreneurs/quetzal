package title_test

import (
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/games/commandos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/snowblind"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
	"github.com/dead-game-entrepreneurs/quetzal/internal/title"
)

var publicIP = netip.MustParseAddr("192.0.2.10")

// clearTitleEnv empties every Commandos and Snowblind setting the caller's
// environment may hold, so each test sees only the overrides it sets.
func clearTitleEnv(t *testing.T) {
	t.Helper()
	for _, title := range []string{"COMMANDOS", "SNOWBLIND"} {
		for _, name := range []string{"BIND", "PUBLIC_IP", "AUTH_PORT", "SECURE_PORT", "RELAY_FIRST_PORT", "RELAY_LAST_PORT", "PAYLOAD_MODE", "RELAY_MODE"} {
			t.Setenv("QUETZAL_"+title+"_"+name, "")
		}
	}
}

func TestConfigLoadsTitleEnvironment(t *testing.T) {
	clearTitleEnv(t)
	t.Setenv("QUETZAL_SNOWBLIND_AUTH_PORT", "14015")
	t.Setenv("QUETZAL_SNOWBLIND_PAYLOAD_MODE", "raw")
	t.Setenv("QUETZAL_SNOWBLIND_RELAY_MODE", "direct")
	t.Setenv("QUETZAL_COMMANDOS_PUBLIC_IP", "198.51.100.7")
	c, err := snowblind.LoadConfig("0.0.0.0", publicIP, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if c.AuthPort != 14015 || c.SecurePort != 13016 || c.PayloadMode != "raw" || c.RelayPool() != nil {
		t.Fatalf("snowblind config %+v", c)
	}
	d, err := commandos.LoadConfig("0.0.0.0", publicIP, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	if d.PublicIP != netip.MustParseAddr("198.51.100.7") || d.AuthPort != 30060 || len(d.RelayPool()) != 1 || d.RelayPool()[0].First != 30600 {
		t.Fatalf("commandos config %+v", d)
	}
}

func TestConfigErrorsNameTheTitle(t *testing.T) {
	t.Run("port overlap", func(t *testing.T) {
		clearTitleEnv(t)
		t.Setenv("QUETZAL_COMMANDOS_SECURE_PORT", "30060")
		if _, err := commandos.LoadConfig("0.0.0.0", publicIP, t.TempDir()); err == nil || !strings.Contains(err.Error(), "Commandos auth and secure ports overlap") {
			t.Fatalf("overlap error %v", err)
		}
	})
	t.Run("relay overlap", func(t *testing.T) {
		clearTitleEnv(t)
		t.Setenv("QUETZAL_SNOWBLIND_RELAY_FIRST_PORT", "13000")
		t.Setenv("QUETZAL_SNOWBLIND_RELAY_LAST_PORT", "13100")
		if _, err := snowblind.LoadConfig("0.0.0.0", publicIP, t.TempDir()); err == nil || !strings.Contains(err.Error(), "Snowblind relay pool overlaps a backend port") {
			t.Fatalf("relay overlap error %v", err)
		}
	})
	t.Run("payload mode", func(t *testing.T) {
		clearTitleEnv(t)
		t.Setenv("QUETZAL_SNOWBLIND_PAYLOAD_MODE", "zlib")
		if _, err := snowblind.LoadConfig("0.0.0.0", publicIP, t.TempDir()); err == nil || !strings.Contains(err.Error(), "Snowblind payload mode must be raw, plain or rc4") {
			t.Fatalf("payload mode error %v", err)
		}
	})
}

func TestCheckSocketsRequiresConfiguredOrder(t *testing.T) {
	var sockets []*net.UDPConn
	for range 2 {
		conn, err := net.ListenUDP("udp4", &net.UDPAddr{IP: net.IPv4(127, 0, 0, 1)})
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		sockets = append(sockets, conn)
	}
	first := uint16(sockets[0].LocalAddr().(*net.UDPAddr).Port)
	second := uint16(sockets[1].LocalAddr().(*net.UDPAddr).Port)
	if err := title.CheckSockets(sockets, first, second); err != nil {
		t.Fatal(err)
	}
	if err := title.CheckSockets(sockets, 0, 0); err != nil {
		t.Fatal(err)
	}
	if title.CheckSockets(sockets, second, first) == nil || title.CheckSockets(sockets[:1], first, second) == nil {
		t.Fatal("accepted sockets out of order")
	}
}

// A standalone title's own version 2 file keeps its profile records under
// that title, where its services read them.
func TestStandaloneAccountsKeepTheirTitlesRecords(t *testing.T) {
	dir := t.TempDir()
	legacy := `{"version":2,"next_pid":1001,"accounts":[{"name":"Ace","pid":1000,"initial_hash":"00000000000000000000000000000000","public_data":{"type":"P","payload":"AQ=="},"private_data":{"type":"Q","payload":"Ag=="}}]}`
	if err := os.WriteFile(filepath.Join(dir, "accounts.json"), []byte(legacy), 0o600); err != nil {
		t.Fatal(err)
	}
	store, err := title.Accounts(nil, storage.Dir(dir), "snowblind", accounts.NamePolicy{})
	if err != nil {
		t.Fatal(err)
	}
	ace, ok := store.Lookup("Ace")
	if r, found := ace.Data["snowblind"]; !ok || !found || r.Public.Type != "P" || len(ace.Data) != 1 {
		t.Fatalf("records %+v", ace.Data)
	}
}
