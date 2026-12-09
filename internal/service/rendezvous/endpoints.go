package rendezvous

import (
	"errors"
	"net"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
)

// NewEndpoints composes auth and secure roles over application-owned sockets
// in auth, secure order, sharing one account store and ticket book. Further
// sockets are alternate auth endpoints served by the same auth role with the
// auth transport. The advertised secure port always comes from the actual
// second socket, including ephemeral test binds.
func NewEndpoints(sockets []*net.UDPConn, options Options, transport [2]prudp.Options) ([]*prudp.Server, error) {
	if len(sockets) < 2 {
		return nil, errors.New("quazal: two distinct auth/secure sockets required")
	}
	seen := map[*net.UDPConn]bool{}
	for _, conn := range sockets {
		if conn == nil || seen[conn] {
			return nil, errors.New("quazal: two distinct auth/secure sockets required")
		}
		seen[conn] = true
		addr, ok := conn.LocalAddr().(*net.UDPAddr)
		if !ok || !addr.AddrPort().Addr().Is4() || conn.RemoteAddr() != nil {
			return nil, errors.New("quazal: unconnected IPv4 sockets required")
		}
	}
	if options.Tickets == nil {
		options.Tickets = NewTickets()
	}
	options.SecurePort = sockets[1].LocalAddr().(*net.UDPAddr).AddrPort().Port()
	var servers []*prudp.Server
	fail := func(err error) ([]*prudp.Server, error) {
		for _, s := range servers {
			_ = s.Close()
		}
		return nil, err
	}
	var auth *Service
	for i, conn := range sockets {
		var handler *Service
		opts := transport[0]
		switch i {
		case 0, 1:
			options.Role = []Role{Auth, Secure}[i]
			created, err := New(options)
			if err != nil {
				return fail(err)
			}
			handler = created
			if i == 0 {
				auth = created
			} else {
				opts = transport[1]
			}
		default:
			handler = auth
		}
		opts.Handler = handler
		opts.Conn = conn
		opts.Bind = conn.LocalAddr().(*net.UDPAddr).AddrPort()
		server, err := prudp.New(opts)
		if err != nil {
			return fail(err)
		}
		servers = append(servers, server)
	}
	return servers, nil
}
