// Package commandos implements the US PS2 Commandos Strike Force backend: the
// shared Rendez-Vous core with the title's own signup principal and password
// changes, plus MatchMaking gatherings with regex discovery and peer
// introductions through the shared peer relay.
package commandos

import (
	"encoding/json"
	"errors"
	"log/slog"
	"net"
	"net/http"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service/peerrelay"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service/rendezvous"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
	"github.com/dead-game-entrepreneurs/quetzal/internal/title"
)

// signupPrincipal is the bootstrap name and password the client signs up
// with, in place of the SDK guest.
const signupPrincipal = "**CuentaCrearCSFv1**"

// ChecksumSeed is the transport checksum seed.
const ChecksumSeed = 0xa6

func Definition(log *slog.Logger, c Config, key kerberos.Key) (game.Definition, error) {
	if err := c.Validate(); err != nil {
		return game.Definition{}, err
	}
	if key == (kerberos.Key{}) {
		return game.Definition{}, errors.New("Commandos principal key must not be zero")
	}
	store, err := title.Accounts(c.Accounts, c.Tenant(), "commandos", accounts.NamePolicy{})
	if err != nil {
		return game.Definition{}, err
	}
	lobbies := newSessions()
	var auxiliary []game.UDPService
	if c.RelayMode != "direct" {
		relay, err := peerrelay.New(peerrelay.Options{Config: c.Relay(), Log: log})
		if err != nil {
			return game.Definition{}, err
		}
		lobbies.relay = relay
		lobbies.relayMode = c.RelayMode
		auxiliary = append(auxiliary, relay)
	}
	router := service.NewRouter("commandos", log)
	router.Protocol(21, lobbies.handle)  // MatchMaking
	router.Method(50, 2, lobbies.handle) // MatchMakingExt participants
	hooks := rendezvous.Options{
		Signup:               &rendezvous.SignupPolicy{Name: signupPrincipal, Password: signupPrincipal, Parameter: 0},
		EnablePasswordChange: true,
		GameRegistered:       lobbies.registered, GameDisconnect: lobbies.disconnect, GameProbe: lobbies.probe,
	}
	if lobbies.relay != nil {
		hooks.GameProbeInstructions = lobbies.relay.DrainInstructions
	}
	diagnostics := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/connectivity" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"game": "commandos", "status": "backend_experimental", "sessions": lobbies.count(), "payload_mode": c.PayloadMode, "retail_validated": false, "peer_connectivity": c.RelayMode, "relay": lobbies.relay.Snapshot()})
	})
	return game.Definition{Key: "commandos", Game: "commandos", Name: "Commandos Strike Force", Platform: "PS2", Stats: lobbies.stats, Bind: c.Bind.String(), UDPPorts: []int{int(c.AuthPort), int(c.SecurePort)}, HTTP: diagnostics, Mode: "backend_experimental", Auxiliary: auxiliary, ReservedUDP: c.RelayPool(),
		NewServices: func(sockets []*net.UDPConn, observe game.Observe) ([]game.UDPService, error) {
			if err := title.CheckSockets(sockets, c.AuthPort, c.SecurePort); err != nil {
				return nil, err
			}
			return title.Endpoints(sockets, observe, title.Services{Name: "commandos", PublicIP: c.PublicIP, Key: key, Accounts: store, Log: log,
				Transport: title.Same(title.Payload(ChecksumSeed, c.PayloadMode)), Rendezvous: hooks, Router: router})
		}}, nil
}
