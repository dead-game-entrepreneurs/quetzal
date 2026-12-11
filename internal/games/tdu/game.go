package tdu

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/tdu/connectivity"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/tdu/ednet"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/tdu/nativeproxy"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/tdu/natprobe"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/tdu/presence"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/tdu/sessionmaster"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/tdu/social"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/tdu/titledata"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
	"github.com/dead-game-entrepreneurs/quetzal/internal/title"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"

	"github.com/dead-game-entrepreneurs/quetzal/internal/service/rendezvous"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

// ChecksumSeed is the backend transport checksum seed; payloads use the
// plain wrapper under the default RC4 key.
const ChecksumSeed = 0xbe

// Definition creates tenant state and public resource handlers without binding
// sockets or starting goroutines. The app owns the tenant lock and supplies the
// four bound sockets in auth, secure, native master, native proxy order.
func Definition(log *slog.Logger, c Config, key kerberos.Key) (game.Definition, error) {
	if err := c.Validate(); err != nil {
		return game.Definition{}, err
	}
	if key == (kerberos.Key{}) {
		return game.Definition{}, errors.New("TDU principal key must not be zero")
	}
	if log == nil {
		log = slog.Default()
	}
	resources, err := nativeResources(c)
	if err != nil {
		return game.Definition{}, err
	}
	var sessions *sessionmaster.Service
	var players *presence.Service
	handlers := make(map[uint16]nativeproxy.DataHandler)
	batchHandlers := make(map[uint16]nativeproxy.BatchDataHandler)
	registrations := make(map[uint16]uint16)
	if c.DirectoryPort != 0 {
		catalog, e := presence.LoadActivityCatalog(c.ActivityCatalogPath)
		if e != nil {
			return game.Definition{}, fmt.Errorf("TDU activity catalog: %w", e)
		}
		sessions, err = sessionmaster.New(sessionmaster.Options{Port: c.SessionPort, ActivityCatalog: catalog})
		if err != nil {
			return game.Definition{}, err
		}
		for port, handler := range sessions.BatchHandlers() {
			batchHandlers[port] = handler
		}
		for _, id := range sessionmaster.SupportedActions() {
			registrations[id] = c.SessionPort
		}
		players, err = presence.New(presence.Options{DensityPort: c.DensityPort, UserMapPort: c.UserMapPort})
		if err != nil {
			return game.Definition{}, err
		}
		for port, handler := range players.Handlers() {
			handlers[port] = handler
		}
		for id, port := range players.Registrations() {
			registrations[id] = port
		}
		native, err := ednet.New(ednet.Options{PublicIP: c.PublicIP, DirectoryPort: c.DirectoryPort, ResourcePort: c.ResourcePort, Resources: resources, Registrations: registrations})
		if err != nil {
			return game.Definition{}, fmt.Errorf("TDU native services: %w", err)
		}
		for port, handler := range native.Handlers() {
			handlers[port] = handler
		}
	}
	traceNativeServices(log, handlers, batchHandlers)
	links, err := connectivity.New(connectivity.Options{Membership: func(caller, target uint32) (sessionmaster.Membership, bool) {
		if sessions == nil {
			return sessionmaster.Membership{}, false
		}
		return sessions.Membership(caller, target)
	}, Discovery: func(caller, target uint32) (sessionmaster.Membership, bool) {
		if sessions == nil || players == nil || caller == 0 {
			return sessionmaster.Membership{}, false
		}
		var owner sessionmaster.Owner
		for _, record := range players.Snapshot() {
			if record.Update.UserID != caller {
				continue
			}
			// Multiple live generations claiming this PID cannot identify a
			// native caller. Quazal proof is checked independently by links.
			if owner.Generation != 0 {
				return sessionmaster.Membership{}, false
			}
			owner = sessionmaster.Owner{Remote: record.Owner.Remote, Generation: record.Owner.Generation}
		}
		if owner.Generation == 0 {
			return sessionmaster.Membership{}, false
		}
		return sessions.BrowseIntroduction(owner, target)
	}})
	if err != nil {
		return game.Definition{}, err
	}
	store, err := title.Accounts(c.Accounts, c.Tenant(), "tdu", accounts.NamePolicy{})
	if err != nil {
		return game.Definition{}, fmt.Errorf("TDU accounts: %w", err)
	}
	// TDU has no relationship mutation service yet, so its actual roster is
	// empty. The source-backed reader can accept a persistent roster later.
	friends, err := social.New(store, func(uint32, social.Query) ([]social.Friend, error) { return nil, nil })
	if err != nil {
		return game.Definition{}, err
	}
	titleStore, err := titledata.Open(c.Tenant().Doc("title-data"))
	if err != nil {
		return game.Definition{}, fmt.Errorf("TDU title data: %w", err)
	}
	titleService, err := titledata.New(titleStore, store)
	if err != nil {
		return game.Definition{}, err
	}
	router := service.NewRouter("tdu", log)
	// SecureConnection 11/2 bridges registrations to native session members.
	router.Method(11, 2, links.HandleRPC)
	router.Protocol(20, func(_ prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return friends.Handle(pid, request) // Friends
	})
	titleRPC := func(_ prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return titleService.Handle(pid, request)
	}
	router.Protocol(102, titleRPC) // challenges
	router.Protocol(103, titleRPC) // event statistics
	// 104/1 returns the bootstrap IPv4, before and after signing in. The
	// retail output slot reads four raw address bytes, not a little-endian
	// SDK integer (0x247b10 -> 0x236320).
	router.Method(104, 1, func(_ prudp.Peer, _ uint32, request rmc.Request) ([]byte, error) {
		if len(request.Args) != 0 {
			return nil, errors.New("TDU bootstrap accepts no arguments")
		}
		ip := c.PublicIP.As4()
		return ip[:], nil
	})
	router.AllowGuest(104, 1)
	online := newOnlineSet()
	hooks := rendezvous.Options{RegisteredURLScheme: "prudps",
		GameRegistered: func(peer prudp.Peer, pid uint32, url string) {
			online.registered(peer, pid)
			links.Registered(peer, pid, url)
		},
		GameDisconnect: func(peer prudp.Peer, pid uint32) {
			online.disconnect(peer, pid)
			links.Disconnect(peer, pid)
		},
		GameConnectionURLs: links.ConnectionURLs, GameProbe: links.Probe, GameProbeInstructions: links.ProbeInstructions}
	diagnostics := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/connectivity" {
			http.NotFound(w, r)
			return
		}
		sessionCount, playerCount := 0, 0
		if sessions != nil {
			sessionCount = len(sessions.Snapshot())
		}
		if players != nil {
			playerCount = len(players.Snapshot())
		}
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"game": "tdu", "status": "backend_experimental", "sessions": sessionCount, "players": playerCount, "peer_connectivity": "native_direct", "retail_validated": false})
	})
	return game.Definition{Key: "tdu", Game: "tdu", Name: "Test Drive Unlimited", Platform: "PS2",
		Stats: func() game.Stats { return stats(online, sessions) }, Bind: c.Bind.String(), UDPPorts: []int{int(c.AuthPort), int(c.SecurePort), int(c.MasterPort), int(c.ProxyPort)}, HTTP: diagnostics, Mode: "backend_experimental",
		NewServices: func(sockets []*net.UDPConn, observe game.Observe) ([]game.UDPService, error) {
			if len(sockets) != 4 {
				return nil, errors.New("TDU requires four app-bound UDP sockets")
			}
			seen := map[*net.UDPConn]bool{}
			for index, conn := range sockets {
				if conn == nil || seen[conn] || conn.RemoteAddr() != nil {
					return nil, errors.New("TDU requires four distinct UDP sockets")
				}
				seen[conn] = true
				address, ok := conn.LocalAddr().(*net.UDPAddr)
				if !ok || !address.AddrPort().Addr().Is4() {
					return nil, errors.New("TDU sockets must use IPv4")
				}
				configured := []uint16{c.AuthPort, c.SecurePort, c.MasterPort, c.ProxyPort}[index]
				if configured != 0 && address.Port != int(configured) {
					return nil, errors.New("TDU sockets are not in configured port order")
				}
			}
			// The secure endpoint also answers the connectionless public-endpoint
			// probe (natprobe) with its own checksum key.
			transport := title.Same(prudp.Options{ChecksumSeed: ChecksumSeed})
			transport.Secure.UserHandler = natprobe.Handle
			endpoints, err := title.Endpoints(sockets[:2], observe, title.Services{Name: "tdu", PublicIP: c.PublicIP, Key: key, Accounts: store, Log: log,
				Transport: transport, Rendezvous: hooks, Router: router})
			if err != nil {
				return nil, err
			}
			native, err := nativeproxy.New(nativeproxy.Options{MasterConn: sockets[2], ProxyConn: sockets[3], PublicIP: c.PublicIP, Log: log, Observe: observe, Services: handlers, BatchServices: batchHandlers,
				OnDisconnect: func(info nativeproxy.SessionInfo) {
					if sessions != nil {
						sessions.OnDisconnect(info)
					}
					if players != nil {
						players.OnDisconnect(info)
					}
				}})
			if err != nil {
				return nil, err
			}
			return []game.UDPService{endpoints[0], endpoints[1], native}, nil
		}}, nil
}
