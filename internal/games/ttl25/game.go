// Package ttl25 implements the SLUS-210.16 Quazal backend and title services.
package ttl25

import (
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/admin"
	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
	"github.com/dead-game-entrepreneurs/quetzal/internal/title"

	"github.com/dead-game-entrepreneurs/quetzal/internal/service/rendezvous"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

// Ports are the auth, secure and alternate auth endpoints (ttl1-3.quazal.net).
var Ports = []int{30120, 30121, 10100, 10105, 10110}

// ChecksumSeed is the backend transport checksum seed.
const ChecksumSeed = 0xff

// st holds the title's documents; a nil shared store opens the title's own
// accounts (standalone use and tests). news holds the message of the day; nil
// keeps it in memory.
func Definition(log *slog.Logger, publicIP netip.Addr, st storage.Tenant, key kerberos.Key, shared *accounts.Store, news storage.News, connectivity ...RelayConfig) (game.Definition, error) {
	return DefinitionOn(log, publicIP, st, key, shared, news, Ports, connectivity...)
}

// DefinitionOn is Definition on other ports, in Ports order (0 binds an
// ephemeral port, as tests do).
func DefinitionOn(log *slog.Logger, publicIP netip.Addr, st storage.Tenant, key kerberos.Key, shared *accounts.Store, news storage.News, ports []int, connectivity ...RelayConfig) (game.Definition, error) {
	if len(ports) != len(Ports) {
		return game.Definition{}, fmt.Errorf("25 to Life needs %d ports", len(Ports))
	}
	store, err := title.Accounts(shared, st, "25tolife", accounts.NamePolicy{})
	if err != nil {
		return game.Definition{}, err
	}
	ranking, err := openRanking(st.Doc("ranking"))
	if err != nil {
		return game.Definition{}, err
	}
	sessions := newSessions()
	sessions.log = log
	var auxiliary []game.UDPService
	var reserved []game.PortRange
	if len(connectivity) > 1 {
		return game.Definition{}, fmt.Errorf("only one relay configuration is supported")
	}
	if len(connectivity) == 1 {
		if err := connectivity[0].validate(); err != nil {
			return game.Definition{}, err
		}
		if connectivity[0].Mode != "direct" {
			relay, err := newNativeRelay(connectivity[0], log)
			if err != nil {
				return game.Definition{}, err
			}
			sessions.relay = relay
			reserved = append(reserved, game.PortRange{First: int(connectivity[0].FirstPort), Last: int(connectivity[0].LastPort)})
			auxiliary = append(auxiliary, relay)
		}
	}
	community, err := openCommunity(st.Doc("community"), store, sessions)
	if err != nil {
		return game.Definition{}, err
	}
	community.motd = newMessageOfDay(news, log)
	sessions.name = community.accountName
	hooks := rendezvous.Options{ValidateAccountData: ValidateAccountData, SingleRegistration: true,
		GameProbe: sessions.probeTargets, GameConnectionURLs: sessions.connectionURLs, GameStatus: community.status}
	// The transport drains instructions on idle ticks even in direct mode;
	// use that lifecycle hook to expire abandoned migration vacancies too.
	hooks.GameProbeInstructions = func() []rendezvous.ProbeInstruction {
		if err := community.settleExpiredRatings(); err != nil {
			log.Error("rating settlement failed", "err", err)
		}
		return sessions.migrationInstructions()
	}
	hooks.GameRegistered = func(peer prudp.Peer, pid uint32, url string) {
		if err := community.ensureStatistics(pid); err != nil {
			log.Error("initial statistics persistence failed", "pid", pid, "err", err)
		}
		community.status(peer, pid, "Online")
		sessions.registered(peer, pid, url)
	}
	hooks.GameDisconnect = func(peer prudp.Peer, pid uint32) { community.disconnect(peer, pid); sessions.disconnect(peer, pid) }
	router := routes(log, sessions, community, ranking)
	return game.Definition{Key: "25tolife", Game: "25tolife", Name: "25 to Life", Platform: "PS2", Stats: sessions.stats, HTTPPaths: []string{"/TTL/", "/connectivity"}, ReservedUDP: reserved, UDPPorts: ports, HTTP: relayDiagnostics(PatchHandler(log), sessions.relay), Auxiliary: auxiliary, Mode: "accounts_experimental",
		Admin: admin.Features{News: community.motd},
		NewServices: func(sockets []*net.UDPConn, observe game.Observe) ([]game.UDPService, error) {
			// Plain raw/LZO wrapper, backend checksum seed 0xff. Only the
			// secure endpoint sends keepalive PINGs.
			transport := title.Same(title.Retail(ChecksumSeed))
			transport.Secure.KeepAliveInterval = 5 * time.Second
			return title.Endpoints(sockets, observe, title.Services{Name: "25tolife", PublicIP: publicIP, Key: key, Accounts: store, Log: log,
				Transport: transport, Rendezvous: hooks, Router: router})
		}}, nil
}

// PatchHandler exercises the stock no-patch path found in PATCHLIB.REL.
// Retail compatibility still requires a game test.
func PatchHandler(log *slog.Logger) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		event := "http unhandled"
		if r.URL.Path == "/TTL/final-version.txt" && (r.Method == http.MethodGet || r.Method == http.MethodHead) {
			event = "patch check"
		}
		log.Info(event, append(game.HTTPClient(r), "host", r.Host,
			"method", r.Method, "path", r.URL.Path, "status", http.StatusNotFound)...)
		w.Header().Set("Content-Length", "0")
		w.Header().Set("Cache-Control", "no-store")
		w.WriteHeader(http.StatusNotFound)
	})
}
