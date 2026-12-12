// Package game defines the endpoints composed by a game adapter.
package game

import (
	"context"
	"net"
	"net/http"
	"net/netip"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/admin"
)

// Observe records a complete raw UDP datagram, scoped to the owning tenant.
type Observe func(string, netip.AddrPort, netip.AddrPort, []byte) error

// PortRange reserves lazy UDP listeners such as a title's native relay pool.
type PortRange struct{ First, Last int }

type Definition struct {
	// Key identifies the tenant; Game identifies its adapter (defaults to Key).
	Key  string
	Game string
	// Name and Platform are the title as the README lists it, for /api/v1/stats.
	Name, Platform string
	// Stats snapshots the title's live players and lobbies under its own locks,
	// without storage calls. Nil reports nobody online.
	Stats func() Stats
	// Admin is what the title offers the admin API (docs/admin-api.md);
	// the zero value offers nothing.
	Admin       admin.Features
	Bind        string
	ReservedUDP []PortRange
	// HTTPPaths are original retail/diagnostic paths owned by this tenant.
	// Every tenant additionally gets /games/{Key}/ as a scoped HTTP mount.
	HTTPPaths []string
	UDPPorts  []int
	HTTP      http.Handler
	Mode      string
	// NewServices receives all sockets in UDPPorts order after binding and
	// returns the services that serve them (see internal/title). Nil serves
	// capture-only listeners. No goroutines start until it returns.
	NewServices func([]*net.UDPConn, Observe) ([]UDPService, error)
	Auxiliary   []UDPService
}

// Stats is one title's entry in the public stats document (docs/stats-api.md).
// It never holds player, account or room names, addresses or message text.
type Stats struct {
	// PlayersOnline counts distinct signed-in accounts; PlayersInLobbies those
	// of them in a lobby, room or match.
	PlayersOnline, PlayersInLobbies int
	Lobbies                         []Lobby
}

// Lobby is one open lobby, room or match. Zero values mean unknown: no
// capacity, game type, map or start time.
type Lobby struct {
	// ID is stable for the lobby's lifetime and never derived from a name.
	ID         string
	Playing    bool
	Players    int
	MaxPlayers int
	// GameType and Map are the names players see where the title's notes
	// establish them, otherwise the raw value ("map 7").
	GameType, Map string
	// Attributes are other settings: snake_case keys; string, integer, float
	// or bool values.
	Attributes map[string]any
	StartedAt  time.Time
}

type UDPService interface {
	Serve(context.Context) error
	Close() error
}

// HTTPClient returns the ip and port log fields for an HTTP request's client
// (docs/logging.md).
func HTTPClient(r *http.Request) []any {
	addr, err := netip.ParseAddrPort(r.RemoteAddr)
	if err != nil {
		return []any{"ip", r.RemoteAddr}
	}
	return []any{"ip", addr.Addr().Unmap().String(), "port", addr.Port()}
}
