// Package rsvpsp implements the Tom Clancy's Rainbow Six Vegas (US PSP,
// ULUS-10206) Quazal backend: guest login, signup with the Spark profile
// records and named login through the shared Rendez-Vous services, hosted
// matches through the Spark title protocol, and empty answers to the other
// Spark lists (stats, friends, invitations). Other title calls are logged and
// refused.
package rsvpsp

import (
	"log/slog"
	"net"
	"net/netip"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
	"github.com/dead-game-entrepreneurs/quetzal/internal/title"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"

	"github.com/dead-game-entrepreneurs/quetzal/internal/service/rendezvous"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

const (
	// AuthPort is stored by the backend settings constructor 0x0892f4bc next
	// to rsvegaspsp.quazal.net (the EU host uses 30390).
	AuthPort = 30380
	// SecurePort is advertised by the server in the login reply; the client
	// does not fix it.
	SecurePort = 30381
	// ChecksumSeed is the byte sum of the US access key "R6V3g4s": stream
	// setup 0x08bc7e44 passes the key copied to 0x08f6ad44 to 0x08c1f820,
	// which sums its bytes. (The EU key "oc9NeH4p" would give 0xaa.)
	ChecksumSeed = 0x1f
)

// Definition returns the retail-port tenant.
// st holds the title's documents; a nil shared store opens the title's own
// accounts (standalone use and tests).
func Definition(log *slog.Logger, publicIP netip.Addr, st storage.Tenant, key kerberos.Key, shared *accounts.Store) (game.Definition, error) {
	return DefinitionOn(log, publicIP, AuthPort, SecurePort, st, key, shared)
}

// DefinitionOn is Definition on other auth and secure ports (0 binds an
// ephemeral port, as tests do).
func DefinitionOn(log *slog.Logger, publicIP netip.Addr, authPort, securePort uint16, st storage.Tenant, key kerberos.Key, shared *accounts.Store) (game.Definition, error) {
	store, err := title.Accounts(shared, st, "rsvpsp", accounts.NamePolicy{})
	if err != nil {
		return game.Definition{}, err
	}
	hosted := newGames(log, func(pid uint32) string {
		if account, ok := store.LookupPID(pid); ok {
			return account.Name
		}
		return ""
	})
	friends, err := openSocial(st.Doc("friends"), hosted, func(name string) (uint32, bool) {
		account, ok := store.Lookup(name)
		return account.PID, ok
	})
	if err != nil {
		return game.Definition{}, err
	}
	stats, err := openCareers(st.Doc("stats"), hosted, friends.friendsOf)
	if err != nil {
		return game.Definition{}, err
	}
	friends.rating = stats.rating
	hosted.reported = func(results []matchResult, seconds uint32) error {
		if err := stats.commit(results, seconds); err != nil {
			log.Error("stats not saved", "err", err)
			return err
		}
		for _, r := range results {
			log.Info("stats counted", "pid", r.pid, "values", r.values, "seconds", seconds)
		}
		return nil
	}
	router := service.NewRouter("rsvpsp", log)
	router.Method(SparkProtocol, 10, func(_ prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return friends.list(pid, request.Args)
	})
	router.Method(SparkProtocol, 11, func(_ prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return friends.info(pid, request.Args)
	})
	router.Methods(SparkProtocol, []uint32{6, 7, 8, 17}, func(_ prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return stats.spark(pid, request)
	})
	router.Protocol(SparkProtocol, optional(hosted.spark)) // hosted matches
	router.Protocol(FriendsProtocol, func(_ prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		reply, ok, err := friends.friends(pid, request)
		if !ok {
			return nil, errUnsupported
		}
		return reply, err
	})
	router.Method(21, 18, func(_ prudp.Peer, _ uint32, request rmc.Request) ([]byte, error) {
		return hosted.findByDescription(request.Args)
	})
	router.Method(21, 39, func(_ prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return hosted.updateURLs(pid, request.Args)
	})
	router.Method(3, 3, func(_ prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return hosted.probeExt(pid, request.Args)
	})
	hooks := rendezvous.Options{SingleRegistration: true, ValidateAccountData: ValidateAccountData,
		GameDisconnect: hosted.disconnect, GameRegistered: hosted.registered, GameServerCalls: hosted.serverCalls}
	// Core constructor 0x08c19918 installs only the LZO compressor (flag
	// 0x08e0118c is 1 in .data and never written) and no transport RC4, so
	// payloads use the plain raw/LZO wrapper.
	transport := title.Same(title.Retail(ChecksumSeed))
	// The public-URL probe before hosting arrives on the secure port.
	transport.Secure.UserHandler = publicURL
	return game.Definition{Key: "rsvpsp", Game: "rsvpsp", Name: "Tom Clancy's Rainbow Six Vegas", Platform: "PSP", Stats: hosted.stats, UDPPorts: []int{int(authPort), int(securePort)}, Mode: "accounts_experimental",
		NewServices: func(sockets []*net.UDPConn, observe game.Observe) ([]game.UDPService, error) {
			if err := title.CheckSockets(sockets, authPort, securePort); err != nil {
				return nil, err
			}
			return title.Endpoints(sockets, observe, title.Services{Name: "rsvpsp", PublicIP: publicIP, Key: key, Accounts: store, Log: log,
				Transport: transport, Rendezvous: hooks, Router: router})
		}}, nil
}

// optional adapts a handler that reports whether it took the call.
func optional(h func(prudp.Peer, uint32, rmc.Request) ([]byte, bool, error)) service.Handler {
	return func(peer prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		reply, ok, err := h(peer, pid, request)
		if !ok {
			return nil, errUnsupported
		}
		return reply, err
	}
}
