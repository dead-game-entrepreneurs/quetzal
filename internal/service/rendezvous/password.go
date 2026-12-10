package rendezvous

import (
	"encoding/hex"
	"errors"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
)

func (s *Service) currentCredentials(state *peerState) bool {
	s.options.Tickets.mu.Lock()
	defer s.options.Tickets.mu.Unlock()
	return state.credentialVersion == s.options.Tickets.versions[state.pid]
}

func (s *Service) changePassword(state *peerState, args []byte) ([]byte, error) {
	if !state.proof || !state.registered || state.guest {
		return nil, errors.New("password change requires a registered named account")
	}
	r := ddl.NewReader(args)
	text := r.String(32)
	if !r.Done() || len(text) != 32 {
		return nil, ddl.ErrMalformed
	}
	raw, err := hex.DecodeString(text)
	if err != nil {
		return nil, ddl.ErrMalformed
	}
	var initial kerberos.Key
	copy(initial[:], raw)
	// Persist and revoke under the ticket lock so no ticket is issued with
	// the new key at the old credential version.
	book := s.options.Tickets
	book.mu.Lock()
	err = s.options.Store.ChangePassword(state.pid, initial)
	var others []*Service
	if err == nil {
		book.revokeLocked(state.pid)
		others = book.othersLocked(s)
	}
	book.mu.Unlock()
	if err != nil {
		return nil, err
	}
	s.options.Log.Info("password changed", append(state.peer.LogFields(), "pid", state.pid)...)
	// The changing connection keeps its transport so this reply arrives; it
	// can no longer register or call anything with the old credentials.
	if state.registered && s.options.GameDisconnect != nil {
		s.options.GameDisconnect(state.peer, state.pid)
	}
	state.registered = false
	s.retireLocked(state.pid)
	// Other titles' services lock themselves, so they retire the account on
	// their own goroutines; until then, DrainOutbound sends nothing to a peer
	// whose credentials were revoked.
	for _, other := range others {
		go other.retire(state.pid)
	}
	return []byte{1}, nil
}

// retire closes pid's connections whose credentials a password change in
// another title sharing the ticket book revoked.
func (s *Service) retire(pid uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.retireLocked(pid)
}

// retireLocked closes every other connection of pid with revoked
// credentials: the title's disconnect hook runs, queued messages to it are
// dropped, and the transport drops the connection with any reliable packets
// it is still resending.
func (s *Service) retireLocked(pid uint32) {
	for _, other := range s.peers {
		if other.pid == pid && other.proof && !other.guest && other.registered && !s.currentCredentials(other) {
			s.disconnectLocked(other.peer, "credentials revoked by a password change")
			s.outbound = append(s.outbound, prudp.OutboundMessage{Peer: other.peer, Retire: true})
		}
	}
}
