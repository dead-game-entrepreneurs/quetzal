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

// ChangePassword only persists a new initial hash; no raw password reaches
// storage. It does not revoke anything: callers must also revoke the
// account's tickets and live proofs, as AccountManagement 25/4 in the
// Rendez-Vous core does under its ticket lock. Changing a password from
// outside a running server is only safe while that tenant is stopped.
func (s *Store) ChangePassword(pid uint32, initial kerberos.Key) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := make(map[string]Account, len(s.accounts))
	found := false
	var changed Account
	for name, account := range s.accounts {
		if account.PID == pid {
			account.InitialKey = initial
			found = true
			changed = account
		}
		updated[name] = account
	}
	if !found {
		return errors.New("quazal: account unavailable")
	}
	if err := s.backend.Commit(updated, changed, s.nextPID); err != nil {
		return err
	}
	s.accounts = updated
	return nil
}
