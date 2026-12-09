// Package title assembles a Quazal title from the shared services.
//
// Every supported game runs the same Rendez-Vous core on an auth and a secure
// UDP endpoint (internal/service/rendezvous) and differs in three ways, which
// a game package states and nothing else:
//
//   - its PRUDP dialect (checksum seed, payload wrapper, packet sizes and
//     retries, keepalives, connectionless USER handlers): Transport;
//   - its Rendez-Vous policy and lifecycle hooks (signup principal, password
//     change, StationURL scheme, account data schema, registration, NAT and
//     server calls): Services.Rendezvous;
//   - the protocols it composes on the secure server (MatchMaking, Friends,
//     Ranking, Health, its own numbered protocols): Services.Router.
//
// A game's internal/games/<key> package opens its stores, builds those
// services and returns a game.Definition whose NewServices calls Endpoints.
package title

import (
	"errors"
	"log/slog"
	"net"
	"net/netip"
	"path/filepath"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service/rendezvous"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

// Transport is a title's PRUDP dialect on its auth and secure endpoints.
// Alternate auth endpoints use Auth.
type Transport struct{ Auth, Secure prudp.Options }

// Same uses one dialect on both endpoints.
func Same(options prudp.Options) Transport { return Transport{Auth: options, Secure: options} }

// Retail is the plain-wrapper transport with the retail-sized budget that 25
// to Life, World Championship Cards and Rainbow Six Vegas share: 1000-byte
// datagrams and about 15 seconds of reliable retransmission (20 tries, 750 ms
// apart). Smaller budgets dropped retail players with "reliable retries
// exhausted".
func Retail(seed byte) prudp.Options {
	return prudp.Options{ChecksumSeed: seed, PlainPayload: true, MaxDatagramSize: 1000, MaxRetries: 20, RetryInterval: 750 * time.Millisecond}
}

// Payload selects a configurable payload wrapper ("plain", "raw" or "rc4")
// on otherwise default transport options.
func Payload(seed byte, mode string) prudp.Options {
	return prudp.Options{ChecksumSeed: seed, PlainPayload: mode == "plain", RawPayload: mode == "raw"}
}

// Services is what one title composes on the Rendez-Vous core.
type Services struct {
	// Name labels the title in refusal logs ("<name> unsupported rpc").
	Name     string
	PublicIP netip.Addr
	Key      kerberos.Key
	// Accounts is the shared store (accounts.OpenGlobal); Names is this
	// title's name rule within it.
	Accounts  *accounts.Store
	Names     accounts.NamePolicy
	Log       *slog.Logger
	Transport Transport
	// Rendezvous carries the title's core policy and hooks. Endpoints fills in
	// the role, addresses, keys, store, ticket book, logger and GameRPC.
	Rendezvous rendezvous.Options
	// Router holds the title's protocols; nil serves only the core.
	Router *service.Router
}

// Endpoints builds the auth and secure servers over sockets in auth, secure
// order (further sockets are alternate auth endpoints). It starts nothing.
func Endpoints(sockets []*net.UDPConn, observe game.Observe, s Services) ([]game.UDPService, error) {
	if s.Accounts == nil {
		return nil, errors.New("title: account store required")
	}
	options := s.Rendezvous
	options.PublicIP = s.PublicIP
	options.ServerPID = 2
	options.PrincipalKey = s.Key
	options.Store = s.Accounts
	options.Title = s.Name
	options.Names = s.Names
	options.Log = s.Log
	if options.Tickets == nil {
		options.Tickets = rendezvous.TicketsFor(s.Accounts)
	}
	if s.Router != nil {
		options.GameRPC = s.Router.Serve
		options.AllowGuestGameRPC = s.Router.AllowsGuest
	}
	transport := [2]prudp.Options{s.Transport.Auth, s.Transport.Secure}
	for i := range transport {
		transport[i].Log = s.Log
		transport[i].Observe = observe
	}
	servers, err := rendezvous.NewEndpoints(sockets, options, transport)
	if err != nil {
		return nil, err
	}
	out := make([]game.UDPService, len(servers))
	for i, server := range servers {
		out[i] = server
	}
	return out, nil
}

// CheckSockets verifies app-bound sockets arrive in configured order. A zero
// configured port accepts any (ephemeral test) port.
func CheckSockets(sockets []*net.UDPConn, ports ...uint16) error {
	if len(sockets) != len(ports) {
		return errors.New("title: unexpected number of sockets")
	}
	for i, conn := range sockets {
		if conn == nil {
			return errors.New("title: nil socket")
		}
		addr, ok := conn.LocalAddr().(*net.UDPAddr)
		if !ok || (ports[i] != 0 && addr.Port != int(ports[i])) {
			return errors.New("title: sockets are not in configured order")
		}
	}
	return nil
}

// Accounts returns the shared store when the app supplies one. Standalone
// (tests), a title kept in a directory opens its own accounts.json there.
func Accounts(shared *accounts.Store, st storage.Tenant, key string, names accounts.NamePolicy) (*accounts.Store, error) {
	if shared != nil {
		return shared, nil
	}
	dir, ok := st.(storage.Dir)
	if !ok {
		return nil, errors.New("title: the shared account store is required")
	}
	// Its version 1 and 2 records are the title's own.
	return accounts.OpenTitleFile(filepath.Join(string(dir), "accounts.json"), names, key)
}
