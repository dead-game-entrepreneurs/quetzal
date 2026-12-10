// Package wcc implements the World Championship Cards (US PS2, SLUS-213.40)
// Quazal backend: accounts and login through the shared Rendez-Vous services,
// plus the title's matchmaking and health checks.
package wcc

import (
	"encoding/json"
	"log/slog"
	"net"
	"net/http"
	"net/netip"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service/health"
	"github.com/dead-game-entrepreneurs/quetzal/internal/title"

	"github.com/dead-game-entrepreneurs/quetzal/internal/service/rendezvous"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

const (
	// AuthPort is written by the backend settings constructor 0x0028ee38
	// next to wcclive.quazal.net.
	AuthPort = 30280
	// SecurePort is advertised by the server in the login reply; the client
	// does not fix it.
	SecurePort = 30281
	// ChecksumSeed is the byte sum of access key "uh85sn" (0x006e3818),
	// installed through 0x003d13e0 and summed by 0x003837a0.
	ChecksumSeed = 0x2b
)

// Definition returns the retail-port tenant.
// A nil shared store opens the title's own accounts (standalone use, tests).
func Definition(log *slog.Logger, publicIP netip.Addr, st storage.Tenant, key kerberos.Key, shared *accounts.Store) (game.Definition, error) {
	return DefinitionOn(log, publicIP, AuthPort, SecurePort, st, key, shared)
}

// DefinitionOn is Definition on other auth and secure ports (0 binds an
// ephemeral port, as tests do).
func DefinitionOn(log *slog.Logger, publicIP netip.Addr, authPort, securePort uint16, st storage.Tenant, key kerberos.Key, shared *accounts.Store) (game.Definition, error) {
	names := accounts.NamePolicy{InnerSpaces: true}
	// The title's name entry allows spaces between characters ("Spaces are
	// not allowed at the beginning or at the end of the player name. However,
	// spaces are allowed inbetween characters." in DATA/SHELL.WAD).
	store, err := title.Accounts(shared, st, "wcc", names)
	if err != nil {
		return game.Definition{}, err
	}
	name := func(pid uint32) string {
		if account, ok := store.LookupPID(pid); ok {
			return account.Name
		}
		return ""
	}
	gatherings := newRegistry(log, name)
	router := service.NewRouter("wcc", log)
	router.Protocol(21, gatherings.matchmaking) // MatchMaking
	router.Protocol(50, gatherings.extension)   // MatchMakingExt
	// Health (18) and Monitoring (19) are bound together by 0x003f2680; the
	// title pings 18/1 from 0x0028f3e0, before and after signing in.
	health.Register(router)
	hooks := rendezvous.Options{SingleRegistration: true,
		GameRegistered: gatherings.registered, GameDisconnect: gatherings.disconnect,
		GameProbe: gatherings.probeTargets, GameConnectionURLs: gatherings.connectionURLs,
		GameProbeInstructions: gatherings.probeInstructions, GameServerCalls: gatherings.serverCalls}
	diagnostics := http.NewServeMux()
	diagnostics.HandleFunc("GET /connectivity", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.Header().Set("Cache-Control", "no-store")
		_ = json.NewEncoder(w).Encode(gatherings.snapshot())
	})
	return game.Definition{Key: "wcc", Game: "wcc", Name: "World Championship Cards", Platform: "PS2", Stats: gatherings.stats, UDPPorts: []int{int(authPort), int(securePort)}, HTTP: diagnostics, Mode: "accounts_experimental",
		NewServices: func(sockets []*net.UDPConn, observe game.Observe) ([]game.UDPService, error) {
			if err := title.CheckSockets(sockets, authPort, securePort); err != nil {
				return nil, err
			}
			// Title init never calls the RC4 enabler 0x00355388, so payloads use
			// the plain raw/LZO wrapper (compression flag 0x00656c40 defaults on).
			// A WCC session dropped a player with "reliable retries exhausted"
			// under the default retry budget, hence the retail-sized one.
			return title.Endpoints(sockets, observe, title.Services{Name: "wcc", PublicIP: publicIP, Key: key, Accounts: store, Names: names, Log: log,
				Transport: title.Same(title.Retail(ChecksumSeed)), Rendezvous: hooks, Router: router})
		}}, nil
}
