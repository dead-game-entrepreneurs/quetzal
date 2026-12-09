package accounts

import (
	"bytes"
	"errors"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
)

// MaxData bounds each stored account data record body.
const MaxData = 16 * 1024

func cloneData(data *ddl.AnyData) *ddl.AnyData {
	if data == nil {
		return nil
	}
	return &ddl.AnyData{Type: data.Type, Payload: bytes.Clone(data.Payload)}
}

// ValidData reports whether a record has a usable type name and bounded body.
func ValidData(data *ddl.AnyData) bool {
	return data != nil && len(data.Type) > 0 && len(data.Type) <= 128 && !bytes.ContainsRune([]byte(data.Type), 0) && len(data.Payload) <= MaxData
}

// ChangePassword persists a new initial hash. The Rendez-Vous core revokes
// the account's tickets and live proofs; no raw password reaches storage.
func (s *Store) ChangePassword(pid uint32, initial kerberos.Key) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := make(map[string]Account, len(s.accounts))
	found := false
	for name, account := range s.accounts {
		if account.PID == pid {
			account.InitialKey = initial
			found = true
		}
		updated[name] = account
	}
	if !found {
		return errors.New("quazal: account unavailable")
	}
	if err := s.persist(updated, s.nextPID); err != nil {
		return err
	}
	s.accounts = updated
	return nil
}
