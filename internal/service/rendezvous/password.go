package rendezvous

import (
	"encoding/hex"
	"errors"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"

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
	if err == nil {
		book.revokeLocked(state.pid)
	}
	book.mu.Unlock()
	if err != nil {
		return nil, err
	}
	for _, other := range s.peers {
		if other.pid == state.pid && other.proof && other.registered && !other.guest {
			if s.options.GameDisconnect != nil {
				s.options.GameDisconnect(other.peer, other.pid)
			}
			other.registered = false
		}
	}
	return []byte{1}, nil
}
