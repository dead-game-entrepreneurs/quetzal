package accounts

import (
	"errors"
	"sort"
	"strconv"
)

// Merge brings an account from a title's pre-global account file into the
// shared store and returns the shared account it becomes.
//
// The account with the same name (names are case-insensitive) is the same
// player, whatever the password: the community is small, and players reuse
// their name in every title but not always their password. The shared
// account keeps the name, PID and password it already has (titles merged
// earlier win) and gains the title's profile records, and its contact if it
// had none. Callers compare InitialKey to find players who must now sign in
// with another title's password.
//
// claimed holds the shared PIDs this title's earlier accounts became. Two
// accounts of one title are two players even if the shared store's names
// cannot tell them apart, so the second is not merged into the first: it is
// renamed to fit "_<suffix>" (then "_<suffix>2", ...) within 15 characters.
// A name nobody holds becomes a new account with a fresh PID.
//
// The result is deterministic, so re-running a migration that stopped part
// way maps every account to the same shared account again.
func (s *Store) Merge(title, suffix string, from Account, claimed map[uint32]bool) (Account, error) {
	if suffix == "" || len(suffix) > 8 {
		return Account{}, errors.New("quazal: invalid merge suffix")
	}
	for attempt := 0; attempt < 100; attempt++ {
		name := from.Name
		if attempt > 0 {
			name = renamed(from.Name, suffix, attempt)
		}
		existing, taken, err := s.lookupMerge(name)
		if err != nil {
			return Account{}, err
		}
		if !taken {
			return s.createMerged(title, name, from)
		}
		if !claimed[existing.PID] {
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
