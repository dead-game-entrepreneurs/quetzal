package accounts

import (
	"errors"
	"sort"
	"strconv"
)

// Merge brings an account from a title's pre-global account file into the
// shared store and returns the shared account it becomes:
//
//   - the account with the same name and the same password hash, which gains
//     the title's profile records (and its contact, if it had none);
//   - otherwise a new account with a fresh PID. If another player already
//     owns the name, the new account is renamed: the name is cut to fit
//     "_<suffix>" (then "_<suffix>2", "_<suffix>3", ...) within 15 characters.
//
// The result is deterministic, so re-running a migration that stopped part
// way maps every account to the same shared account again.
func (s *Store) Merge(title, suffix string, from Account) (Account, error) {
	if suffix == "" || len(suffix) > 8 {
		return Account{}, errors.New("quazal: invalid merge suffix")
	}
	records, hasRecords := from.Data[title]
	for attempt := 0; attempt < 100; attempt++ {
		name := from.Name
		if attempt > 0 {
			tail := "_" + suffix
			if attempt > 1 {
				tail += strconv.Itoa(attempt)
			}
			base := from.Name
			if len(base)+len(tail) > 15 {
				base = base[:15-len(tail)]
			}
			name = base + tail
		}
		canonical, err := s.Canonical(name)
		if err != nil {
			return Account{}, err
		}
		s.mu.Lock()
		existing, taken := s.accounts[canonical]
		s.mu.Unlock()
		if taken && existing.InitialKey != from.InitialKey {
			continue
		}
		if !taken {
			var data map[string]Records
			if hasRecords {
				data = map[string]Records{title: records}
			}
			return s.create(name, from.InitialKey, from.Contact, data)
		}
		if hasRecords {
			if err := s.UpdateData(title, existing.PID, records.Public, records.Private); err != nil {
				return Account{}, err
			}
		}
		if existing.Contact == "" && from.Contact != "" {
			if err := s.UpdateContact(existing.PID, from.Contact); err != nil {
				return Account{}, err
			}
		}
		account, _ := s.LookupPID(existing.PID)
		return account, nil
	}
	return Account{}, errors.New("quazal: no free name for merged account")
}

// Accounts returns every account, ordered by PID.
func (s *Store) Accounts() []Account {
	s.mu.Lock()
	defer s.mu.Unlock()
	out := make([]Account, 0, len(s.accounts))
	for _, a := range s.accounts {
		a.Data = cloneRecords(a.Data)
		out = append(out, a)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].PID < out[j].PID })
	return out
}

// NextPID is the next PID the store will issue.
func (s *Store) NextPID() uint32 {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.nextPID
}
