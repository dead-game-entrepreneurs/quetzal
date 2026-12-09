// Package snowblind implements the US PS2 Project: Snowblind Rendez-Vous services.
package snowblind

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"
	"path/filepath"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service/peerrelay"

	"github.com/dead-game-entrepreneurs/quetzal/internal/service/ranking"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service/rendezvous"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"

	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
	"github.com/dead-game-entrepreneurs/quetzal/internal/title"
)

// ChecksumSeed is the transport checksum seed.
const ChecksumSeed = 0x02

var rankingSpec = ranking.Spec{Description: "BO3Stats", Name: "BO3Stats"}

func Definition(log *slog.Logger, c Config, key kerberos.Key) (game.Definition, error) {
	if err := c.Validate(); err != nil {
		return game.Definition{}, err
	}
	if key == (kerberos.Key{}) {
		return game.Definition{}, errors.New("Snowblind principal key must not be zero")
	}
	store, err := title.Accounts(c.Accounts, c.StateDir, "snowblind", accounts.NamePolicy{})
	if err != nil {
		return game.Definition{}, err
	}
	rankings, err := ranking.Open(filepath.Join(c.StateDir, "ranking.json"), rankingSpec)
	if err != nil {
		return game.Definition{}, err
	}
	clans, err := openClans(filepath.Join(c.StateDir, "clans.json"), store)
	if err != nil {
		return game.Definition{}, err
	}
	friends, err := openFriends(filepath.Join(c.StateDir, "friends.json"), store)
	if err != nil {
		return game.Definition{}, err
	}
	stats, err := openStats(filepath.Join(c.StateDir, "stats.json"), func(pid uint32) bool { _, ok := store.LookupPID(pid); return ok })
	if err != nil {
		return game.Definition{}, err
	}
	lobbies := newSessions(log, func(pid uint32) string {
		account, ok := store.LookupPID(pid)
		if !ok {
			return ""
		}
		return account.Name
	})
	clans.online = lobbies.online
	lobbies.stats = stats
	friends.online = lobbies.online
	friends.clan = clans.abbreviation
	var auxiliary []game.UDPService
	if c.RelayMode != "direct" {
		relay, err := peerrelay.New(peerrelay.Options{Config: c.Relay(), Log: log})
		if err != nil {
			return game.Definition{}, err
		}
		lobbies.relay, lobbies.relayMode = relay, c.RelayMode
		auxiliary = append(auxiliary, relay)
	}
	rpcs := &startup{ranking: rankings, sessions: lobbies, accounts: store, clans: clans, friends: friends, stats: stats}
	router := service.NewRouter("snowblind", log)
	// MatchMaking (BO3Match/BO3Round and the Ranking gathering), Competition,
	// MatchMakingExt, BO3Stats (101), clans (102) and friends (103).
	for _, protocol := range []byte{21, 26, 50, 101, 102, 103} {
		router.Protocol(protocol, rpcs.handle)
	}
	hooks := rendezvous.Options{
		ValidateAccountData: accounts.ValidateEidos,
		GameRegistered:      lobbies.registered, GameDisconnect: lobbies.disconnect,
		GameProbe: lobbies.probe, GameConnectionURLs: lobbies.connectionURLs,
	}
	if lobbies.relay != nil {
		hooks.GameProbeInstructions = lobbies.relay.DrainInstructions
	}
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/connectivity" && r.Method == http.MethodGet {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"game": "snowblind", "status": "backend_experimental",
				"payload_mode": c.PayloadMode, "retail_validated": false,
				"sessions": lobbies.count(), "peer_connectivity": c.RelayMode,
				"relay": lobbies.relay.Snapshot(),
			})
			return
		}
		patchHandler(log).ServeHTTP(w, r)
	})
	// The older SDK's packet codec consumes the rest of each datagram, so
	// DATA packets omit the size field.
	transport := title.Payload(ChecksumSeed, c.PayloadMode)
	transport.ImplicitPayloadSize = true
	return game.Definition{
		Key: "snowblind", Game: "snowblind", Bind: c.Bind.String(),
		UDPPorts:  []int{int(c.AuthPort), int(c.SecurePort)},
		HTTPPaths: []string{"/psb1a/"}, HTTP: handler, Mode: "backend_experimental",
		Auxiliary: auxiliary, ReservedUDP: c.RelayPool(),
		NewServices: func(sockets []*net.UDPConn, observe game.Observe) ([]game.UDPService, error) {
			return title.Endpoints(sockets, observe, title.Services{Name: "snowblind", PublicIP: c.PublicIP, Key: key, Accounts: store, Log: log,
				Transport: title.Same(transport), Rendezvous: hooks, Router: router})
		},
	}, nil
}
