// Package health answers the SDK's Health (protocol 18) and Monitoring (19)
// PingDaemon calls (method 1): no arguments, one bool reply. Titles that
// ping before signing in (World Championship Cards) may allow guests.
package health

import (
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
)

const (
	Health     byte = 18
	Monitoring byte = 19
)

// Register routes both PingDaemon calls and lets registered guests make them.
func Register(r *service.Router) {
	for _, protocol := range []byte{Health, Monitoring} {
		r.Method(protocol, 1, ping)
		r.AllowGuest(protocol, 1)
	}
}

func ping(_ prudp.Peer, _ uint32, request rmc.Request) ([]byte, error) {
	if len(request.Args) != 0 {
		return nil, ddl.ErrMalformed
	}
	return []byte{1}, nil
}
