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
//   - the same, under a name an earlier title's merge gave it: when the name
//     belongs to someone else, the names those titles rename to (their
//     suffixes, in order) are checked for the same password first, so one
//     player who uses a second password in two titles still gets one account;
//   - otherwise a new account with a fresh PID. If another player already
//     owns the name, the new account is renamed: the name is cut to fit
//     "_<suffix>" (then "_<suffix>2", "_<suffix>3", ...) within 15 characters.
//
// The result is deterministic, so re-running a migration that stopped part
// way maps every account to the same shared account again.
func (s *Store) Merge(title, suffix string, from Account, earlier ...string) (Account, error) {
	for _, sfx := range append([]string{suffix}, earlier...) {
		if sfx == "" || len(sfx) > 8 {
			return Account{}, errors.New("quazal: invalid merge suffix")
		}
	}
	existing, taken, err := s.lookupMerge(from.Name)
	if err != nil {
		return Account{}, err
	}
	if !taken {
		return s.createMerged(title, from.Name, from)
	}
	if existing.InitialKey == from.InitialKey {
		return s.mergeInto(title, existing, from)
	}
	for _, sfx := range earlier {
		for attempt := 1; attempt < 100; attempt++ {
			existing, taken, err := s.lookupMerge(renamed(from.Name, sfx, attempt))
			if err != nil {
				return Account{}, err
			}
			if !taken {
				break
			}
			if existing.InitialKey == from.InitialKey {
				return s.mergeInto(title, existing, from)
			}
		}
	}
	for attempt := 1; attempt < 100; attempt++ {
		name := renamed(from.Name, suffix, attempt)
		existing, taken, err := s.lookupMerge(name)
		if err != nil {
			return Account{}, err
		}
		if !taken {
			return s.createMerged(title, name, from)
		}
		if existing.InitialKey == from.InitialKey {
			return s.mergeInto(title, existing, from)
		}
	}
	return Account{}, errors.New("quazal: no free name for merged account")
}

// renamed is a merge's attempt'th replacement name: name cut to fit
// "_<suffix>" (then "_<suffix>2", ...) within 15 characters.
func renamed(name, suffix string, attempt int) string {
	tail := "_" + suffix
	if attempt > 1 {
		tail += strconv.Itoa(attempt)
	}
	if len(name)+len(tail) > 15 {
		name = name[:15-len(tail)]
	}
	return name + tail
}

func (s *Store) lookupMerge(name string) (Account, bool, error) {
	canonical, err := s.Canonical(name)
	if err != nil {
		return Account{}, false, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[canonical]
	return a, ok, nil
}

func (s *Store) createMerged(title, name string, from Account) (Account, error) {
	var data map[string]Records
	if records, ok := from.Data[title]; ok {
		data = map[string]Records{title: records}
	}
	return s.create(name, from.InitialKey, from.Contact, data)
}

func (s *Store) mergeInto(title string, existing, from Account) (Account, error) {
	if records, ok := from.Data[title]; ok {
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
