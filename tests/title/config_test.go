package title_test

import (
	"net"
	"net/netip"
	"strings"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/games/commandos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/snowblind"
	"github.com/dead-game-entrepreneurs/quetzal/internal/title"
)

var publicIP = netip.MustParseAddr("192.0.2.10")

func TestConfigLoadsTitleEnvironment(t *testing.T) {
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
	t.Setenv("QUETZAL_COMMANDOS_SECURE_PORT", "30060")
	if _, err := commandos.LoadConfig("0.0.0.0", publicIP, t.TempDir()); err == nil || !strings.Contains(err.Error(), "Commandos auth and secure ports overlap") {
		t.Fatalf("overlap error %v", err)
	}
	t.Setenv("QUETZAL_SNOWBLIND_RELAY_FIRST_PORT", "13000")
	t.Setenv("QUETZAL_SNOWBLIND_RELAY_LAST_PORT", "13100")
	if _, err := snowblind.LoadConfig("0.0.0.0", publicIP, t.TempDir()); err == nil || !strings.Contains(err.Error(), "Snowblind relay pool overlaps a backend port") {
		t.Fatalf("relay overlap error %v", err)
	}
	t.Setenv("QUETZAL_SNOWBLIND_PAYLOAD_MODE", "zlib")
	if _, err := snowblind.LoadConfig("0.0.0.0", publicIP, t.TempDir()); err == nil {
		t.Fatal("accepted an unknown payload mode")
	}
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
