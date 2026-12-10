// Package service is what Quetzal's composable protocol services share.
//
// A Quazal title is the Rendez-Vous core (internal/service/rendezvous: the
// auth and secure servers, tickets, accounts and NAT traversal) plus the
// protocols the title composes on its secure server: MatchMaking and its
// extension, Friends, Messaging, Health and Monitoring, Ranking, Competition
// and the title's own numbered protocols. The core hands every RMC call it
// does not own to the title's Router, which dispatches by protocol and method
// to the services the title registered. A call nobody registered is refused
// and logged once here, with metadata only.
package service

import (
	"errors"
	"fmt"
	"log/slog"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
)

// ErrUnsupported marks a protocol or method a title does not implement.
// Handlers return it (wrapped or not) to fall back to the router's refusal.
var ErrUnsupported = errors.New("unsupported protocol or method")

// Handler answers one title RPC from a ticket-proven, registered connection.
// It returns the reply's DDL body; an error becomes a generic RMC failure.
type Handler func(peer prudp.Peer, pid uint32, request rmc.Request) ([]byte, error)

type route struct {
	protocol byte
	method   uint32
}

// Router dispatches a title's RPCs. Build it once at startup; it is read-only
// while serving.
type Router struct {
	name      string
	log       *slog.Logger
	methods   map[route]Handler
	protocols map[byte]Handler
	guests    map[route]bool
}

// NewRouter returns an empty router whose refusals log as "<name> unsupported
// rpc".
func NewRouter(name string, log *slog.Logger) *Router {
	if log == nil {
		log = slog.Default()
	}
	return &Router{name: name, log: log, methods: map[route]Handler{}, protocols: map[byte]Handler{}, guests: map[route]bool{}}
}

// Protocol routes every method of a protocol to h, unless a Method route for
// the same protocol matches first.
func (r *Router) Protocol(protocol byte, h Handler) { r.protocols[protocol] = h }

// Method routes one protocol method to h.
func (r *Router) Method(protocol byte, method uint32, h Handler) {
	r.methods[route{protocol, method}] = h
}

// Methods routes several methods of one protocol to h.
func (r *Router) Methods(protocol byte, methods []uint32, h Handler) {
	for _, method := range methods {
		r.Method(protocol, method, h)
	}
}

// AllowGuest lets registered guests call one routed method. Every other title
// RPC requires a named account.
func (r *Router) AllowGuest(protocol byte, method uint32) { r.guests[route{protocol, method}] = true }

// AllowsGuest reports whether a guest may make this call.
func (r *Router) AllowsGuest(request rmc.Request) bool {
	return r.guests[route{request.Protocol, request.Method}]
}

// Serve dispatches one call. Its signature matches rendezvous.Options.GameRPC.
func (r *Router) Serve(peer prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
	h := r.methods[route{request.Protocol, request.Method}]
	if h == nil {
		h = r.protocols[request.Protocol]
	}
	var err error
	if h != nil {
		var reply []byte
		reply, err = h(peer, pid, request)
		if !errors.Is(err, ErrUnsupported) {
			return reply, err
		}
	} else {
		err = fmt.Errorf("%s protocol %d method %d: %w", r.name, request.Protocol, request.Method, ErrUnsupported)
	}
	// Field tests use this to find operations still to implement. Arguments
	// can hold password hashes and private profile fields: log sizes only.
	r.log.Warn("unsupported rpc", append(peer.LogFields(), "service", r.name, "protocol", request.Protocol, "method", request.Method, "pid", pid, "bytes", len(request.Args))...)
	return nil, err
}

type unsupported string

func (e unsupported) Error() string        { return string(e) }
func (e unsupported) Is(target error) bool { return target == ErrUnsupported }

// Unsupported returns an error with the given text that matches
// ErrUnsupported, so the router logs the refusal like an unrouted call.
func Unsupported(text string) error { return unsupported(text) }
