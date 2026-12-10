package rendezvous

import (
	"errors"
	"strconv"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
)

// ProbeInstruction is a title-authorized native traversal request to a live,
// ticket-proven peer. It is drained by the transport, including on idle ticks.
type ProbeInstruction struct {
	Peer prudp.Peer
	URL  string
}

// ServerCall is a title-authorized server-initiated RMC request to a live peer.
type ServerCall struct {
	Peer     prudp.Peer
	Protocol byte
	Method   uint32
	Args     []byte
}

// The retail protocol-3 dispatcher at 0x5430e8 accepts a list of
// StationURLs for method 1 and one StationURL for method 2. Both replies are
// empty. Method 1 tells the target's live connection to probe the requester.
func (s *Service) requestProbes(peer prudp.Peer, state *peerState, args []byte) ([]byte, error) {
	if !state.proof || !state.registered || state.guest || state.stationURL == "" || s.options.GameProbe == nil {
		return nil, errors.New("probe request requires registered account proof")
	}
	r := ddl.NewReader(args)
	n := r.U32()
	if n > 32 {
		return nil, ddl.ErrMalformed
	}
	urls := make([]string, 0, n)
	for range n {
		urls = append(urls, r.String(512))
	}
	if !r.Done() {
		return nil, ddl.ErrMalformed
	}
	targets, err := s.options.GameProbe(peer, state.pid, urls)
	if err != nil {
		return nil, err
	}
	if len(targets) > 32 || len(targets) > 128-len(s.outbound) {
		return nil, errors.New("probe queue capacity reached")
	}
	now := s.options.Now()
	seen := map[peerID]bool{}
	for _, target := range targets {
		key := peerKey(target)
		other := s.peers[key]
		if seen[key] || key == peerKey(peer) || other == nil || !other.proof || !other.registered || other.guest || !s.currentCredentials(other) {
			return nil, errors.New("probe target is unavailable")
		}
		seen[key] = true
		for id, expiry := range other.probes {
			if !now.Before(expiry) {
				delete(other.probes, id)
			}
		}
		if len(other.probes) >= 32 {
			return nil, errors.New("probe target capacity reached")
		}
	}
	for _, target := range targets {
		other := s.peers[peerKey(target)]
		if other.probes == nil {
			other.probes = map[uint32]time.Time{}
		}
		// Server calls and client requests have separate RMC directions.
		s.nextProbe++
		id := s.nextProbe | 0x80000000
		w := &ddl.Writer{}
		w.String(state.stationURL + ";RVCID=" + strconv.FormatUint(uint64(state.connectionID), 10))
		wire, err := rmc.EncodeRequest(rmc.Request{Protocol: 3, Method: 2, CallID: id, Args: written(w)})
		if err != nil {
			return nil, err
		}
		other.probes[id] = now.Add(10 * time.Second)
		s.outbound = append(s.outbound, prudp.OutboundMessage{Peer: target, Payload: wire})
	}
	s.options.Log.Info("probe initiation queued", append(peer.LogFields(), "pid", state.pid, "targets", len(targets))...)
	return nil, nil
}

func (s *Service) DrainOutbound() []prudp.OutboundMessage {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.options.Role == Secure && s.options.GameProbeInstructions != nil {
		for _, instruction := range s.options.GameProbeInstructions() {
			other := s.peers[peerKey(instruction.Peer)]
			if other == nil || !other.proof || !other.registered || other.guest || !s.currentCredentials(other) || len(instruction.URL) > 512 || len(s.outbound) >= 128 {
				continue
			}
			now := s.options.Now()
			for id, expiry := range other.probes {
				if !now.Before(expiry) {
					delete(other.probes, id)
				}
			}
			if len(other.probes) >= 32 {
				continue
			}
			if other.probes == nil {
				other.probes = map[uint32]time.Time{}
			}
			s.nextProbe++
			id := s.nextProbe | 0x80000000
			w := &ddl.Writer{}
			w.String(instruction.URL)
			wire, err := rmc.EncodeRequest(rmc.Request{Protocol: 3, Method: 2, CallID: id, Args: written(w)})
			if err != nil {
				continue
			}
			other.probes[id] = now.Add(10 * time.Second)
			s.outbound = append(s.outbound, prudp.OutboundMessage{Peer: instruction.Peer, Payload: wire})
		}
	}
	if s.options.Role == Secure && s.options.GameServerCalls != nil {
		for _, call := range s.options.GameServerCalls() {
			other := s.peers[peerKey(call.Peer)]
			if other == nil || !other.proof || !other.registered || other.guest || !s.currentCredentials(other) || len(s.outbound) >= 128 {
				continue
			}
			s.nextProbe++
			wire, err := rmc.EncodeRequest(rmc.Request{Protocol: call.Protocol, Method: call.Method, CallID: s.nextProbe | 0x80000000, Args: call.Args})
			if err != nil {
				continue
			}
			s.outbound = append(s.outbound, prudp.OutboundMessage{Peer: call.Peer, Payload: wire})
		}
	}
	// Credentials can be revoked after a message was queued: send only to
	// peers still registered with current credentials. Retire messages
	// always go, since they close the connection.
	var out []prudp.OutboundMessage
	for _, message := range s.outbound {
		other := s.peers[peerKey(message.Peer)]
		if message.Retire || other != nil && other.proof && other.registered && !other.guest && s.currentCredentials(other) {
			out = append(out, message)
		}
	}
	s.outbound = nil
	return out
}

func (s *Service) probeResponse(peer prudp.Peer, wire []byte) ([][]byte, error) {
	r, err := rmc.ParseResponse(wire)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.peers[peerKey(peer)]
	if s.options.Role != Secure || state == nil || !state.proof || !state.registered || state.guest {
		return nil, errors.New("probe response requires registered account proof")
	}
	expiry, pending := state.probes[r.CallID]
	if r.Protocol != 3 || !pending {
		return nil, nil // ignore unsolicited/duplicate replies; never answer replies
	}
	if r.Success && (r.Method != 2 || len(r.Payload) != 0) {
		return nil, ddl.ErrMalformed
	}
	delete(state.probes, r.CallID)
	s.options.Log.Info("probe initiation acknowledged", append(peer.LogFields(), "pid", state.pid, "success", r.Success, "expired", !s.options.Now().Before(expiry))...)
	return nil, nil
}

// SecureConnection 11/3: CID and PID selectors, then bool + L<StationURL>.
// Verified against request writer 0x5512a0 and dispatcher 0x551498.
func (s *Service) connectionURLs(peer prudp.Peer, state *peerState, args []byte) ([]byte, error) {
	if !state.proof || !state.registered || state.guest || s.options.GameConnectionURLs == nil {
		return nil, errors.New("connection lookup requires registered account proof")
	}
	r := ddl.NewReader(args)
	cid, targetPID := r.U32(), r.U32()
	if !r.Done() {
		return nil, ddl.ErrMalformed
	}
	urls, err := s.options.GameConnectionURLs(peer, state.pid, cid, targetPID)
	if err != nil {
		return nil, err
	}
	if len(urls) > 32 {
		return nil, ddl.ErrMalformed
	}
	w := &ddl.Writer{}
	if len(urls) > 0 {
		w.Raw([]byte{1})
	} else {
		w.Raw([]byte{0})
	}
	w.U32(uint32(len(urls)))
	for _, url := range urls {
		if len(url) > 512 {
			return nil, ddl.ErrMalformed
		}
		w.String(url)
	}
	return w.Bytes()
}

// written returns a writer's bytes; callers only write bounded values.
func written(w *ddl.Writer) []byte {
	b, _ := w.Bytes()
	return b
}
