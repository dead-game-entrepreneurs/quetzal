// Adapted from sibling tdu-server; title differences are documented in docs/games/25tolife/analysis.md.

// Package accounts persists a tenant's Quazal accounts in a versioned private
// JSON file: names, PIDs, initial password hashes (never raw passwords),
// contact fields and the optional public/private account data records.
package accounts

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"unicode/utf8"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/jsonfile"
)

// GuestPID is the SDK guest's PID, reserved in every store.
const GuestPID uint32 = 100

// GuestName is the SDK's guest principal; no account may take it.
const GuestName = "guest"

var (
	ErrAccountExists = errors.New("quazal: account already exists")
	ErrAccountName   = errors.New("quazal: invalid or reserved account name")
)

// Account stores an initial signup hash, never the raw password. One account
// (name, PID, password) serves every title; each title keeps its own profile
// records in Data, keyed by title key.
type Account struct {
	Name       string
	PID        uint32
	InitialKey kerberos.Key
	Contact    string
	Data       map[string]Records
}

// Records is one title's public and private account data.
type Records struct {
	Public  ddl.AnyData `json:"public"`
	Private ddl.AnyData `json:"private"`
}

// Records returns a title's profile records, if the account has them.
func (a Account) Records(title string) (Records, bool) {
	r, ok := a.Data[title]
	return r, ok
}

func cloneRecords(data map[string]Records) map[string]Records {
	if len(data) == 0 {
		return nil
	}
	out := make(map[string]Records, len(data))
	for title, r := range data {
		out[title] = Records{Public: *cloneData(&r.Public), Private: *cloneData(&r.Private)}
	}
	return out
}

type diskAccount struct {
	Name        string `json:"name"`
	PID         uint32 `json:"pid"`
	InitialHash string `json:"initial_hash"`
	// Version 1 and 2 files kept one title's records here (see legacy).
	PublicData  *ddl.AnyData       `json:"public_data,omitempty"`
	PrivateData *ddl.AnyData       `json:"private_data,omitempty"`
	Contact     string             `json:"contact,omitempty"`
	Data        map[string]Records `json:"data,omitempty"`
}
type diskStore struct {
	Version  int           `json:"version"`
	NextPID  uint32        `json:"next_pid"`
	Accounts []diskAccount `json:"accounts"`
}

// Store owns one tenant's accounts. Use one Store instance per account file;
// two independent writers are unsupported.
type Store struct {
	mu       sync.Mutex
	backend  Backend
	nextPID  uint32
	accounts map[string]Account
	reserved map[uint32]bool
	names    NamePolicy
}

// Backend persists a Store: its JSON file (OpenTitleFile) or PostgreSQL
// (internal/storage/postgres). The Store keeps every account in memory and
// commits each change to the backend before publishing it.
type Backend interface {
	// Load returns every account and the next PID to issue.
	Load() ([]Account, uint32, error)
	// Commit persists one created or changed account. all is the complete
	// next set, for backends that rewrite everything.
	Commit(all map[string]Account, changed Account, next uint32) error
}

// LegacyTitle is the title whose records the state root's version 1 and 2
// account file holds: it was 25 to Life's before accounts became global.
const LegacyTitle = "25tolife"

// NamePolicy is a title's account-name rule. The zero value is the original
// rule: 3-15 printable ASCII characters without spaces.
type NamePolicy struct {
	// InnerSpaces also accepts spaces between other characters, but not at
	// the start or end. World Championship Cards documents this rule in its
	// own name-entry error text.
	InnerSpaces bool
}

func (p NamePolicy) canonical(name string) (string, error) {
	if len(name) < 3 || len(name) > 15 {
		return "", ErrAccountName
	}
	for _, b := range []byte(name) {
		if b == ' ' && p.InnerSpaces {
			continue
		}
		if b < 0x21 || b > 0x7e {
			return "", ErrAccountName
		}
	}
	if name[0] == ' ' || name[len(name)-1] == ' ' {
		return "", ErrAccountName
	}
	return strings.ToLower(name), nil
}

// Canonical applies the rule and returns the lookup key.
func (p NamePolicy) Canonical(name string) (string, error) { return p.canonical(name) }

// Canonical applies this store's title name policy and returns the lookup key.
func (s *Store) Canonical(name string) (string, error) { return s.names.canonical(name) }

// Open loads or creates a versioned JSON account file with mode 0600,
// using the default account-name rule.
func Open(path string) (*Store, error) { return OpenWithNames(path, NamePolicy{}) }

// MaxFileBytes bounds an account file. The shared file holds every title's
// players and profile records, so it allows several titles' worth, and a
// write that would exceed it is refused rather than leaving a file the next
// start cannot load.
const MaxFileBytes = 64 << 20

// fileLimit is MaxFileBytes; tests lower it.
var fileLimit int64 = MaxFileBytes

// OpenWithNames is Open with an account-name rule, which also validates names
// already stored in the file. Version 1 and 2 records belong to LegacyTitle.
func OpenWithNames(path string, names NamePolicy) (*Store, error) {
	return OpenTitleFile(path, names, LegacyTitle)
}

// OpenGlobal opens the one account store every title shares. Its name rule
// is the union of the titles' rules (inner spaces allowed); each title checks
// its own rule at login and signup.
func OpenGlobal(path string) (*Store, error) { return OpenWithNames(path, Global) }

// Global is the shared store's name rule.
var Global = NamePolicy{InnerSpaces: true}

// OpenTitleFile opens an account file whose version 1 and 2 records belong
// to the given title (a title's pre-global accounts.json).
func OpenTitleFile(path string, names NamePolicy, legacy string) (*Store, error) {
	if path == "" {
		return nil, errors.New("quazal: account store path is required")
	}
	return OpenBackend(&fileBackend{path: path, legacy: legacy}, names)
}

// OpenBackend loads every account from a backend and checks it.
func OpenBackend(backend Backend, names NamePolicy) (*Store, error) {
	s := &Store{backend: backend, nextPID: 1000, accounts: make(map[string]Account), reserved: map[uint32]bool{0: true, GuestPID: true}, names: names}
	rows, next, err := backend.Load()
	if err != nil {
		return nil, err
	}
	if next < 1000 {
		return nil, errors.New("quazal: invalid account store version or PID counter")
	}
	used := map[uint32]bool{0: true, GuestPID: true}
	for _, row := range rows {
		name, err := s.Canonical(row.Name)
		if err != nil || name == GuestName || row.PID < 1000 || used[row.PID] || row.PID >= next {
			return nil, errors.New("quazal: invalid account identity in store")
		}
		if _, exists := s.accounts[name]; exists {
			return nil, ErrAccountExists
		}
		for title, r := range row.Data {
			if title == "" || len(title) > 64 || !ValidData(&r.Public) || !ValidData(&r.Private) {
				return nil, errors.New("quazal: invalid stored account data")
			}
		}
		if len(row.Contact) > 255 {
			return nil, errors.New("quazal: invalid stored contact")
		}
		row.Data = cloneRecords(row.Data)
		s.accounts[name] = row
		used[row.PID] = true
	}
	s.nextPID = next
	return s, nil
}

// fileBackend is the versioned private JSON file. Version 1 and 2 files kept
// one title's records (legacy); version 3 keeps them per title.
type fileBackend struct {
	path, legacy string
}

func (f *fileBackend) Load() ([]Account, uint32, error) {
	info, err := os.Lstat(f.path)
	if errors.Is(err, os.ErrNotExist) {
		if err := os.MkdirAll(filepath.Dir(f.path), 0700); err != nil {
			return nil, 0, err
		}
		return nil, 1000, f.Commit(nil, Account{}, 1000)
	}
	if err != nil {
		return nil, 0, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0077 != 0 {
		return nil, 0, errors.New("quazal: account file must be regular and private (0600)")
	}
	if info.Size() > fileLimit {
		return nil, 0, errors.New("quazal: account file exceeds size limit")
	}
	file, err := os.Open(f.path)
	if err != nil {
		return nil, 0, err
	}
	defer file.Close()
	decoder := json.NewDecoder(io.LimitReader(file, fileLimit+1))
	decoder.DisallowUnknownFields()
	var disk diskStore
	if err := decoder.Decode(&disk); err != nil {
		return nil, 0, fmt.Errorf("quazal: load account store: %w", err)
	}
	var trailing any
	if err := decoder.Decode(&trailing); err != io.EOF {
		return nil, 0, errors.New("quazal: trailing account store data")
	}
	if disk.Version < 1 || disk.Version > 3 || disk.NextPID < 1000 {
		return nil, 0, errors.New("quazal: invalid account store version or PID counter")
	}
	rows := make([]Account, 0, len(disk.Accounts))
	for _, row := range disk.Accounts {
		key, err := hex.DecodeString(row.InitialHash)
		if err != nil || len(key) != 16 {
			return nil, 0, errors.New("quazal: invalid account hash in store")
		}
		var initial kerberos.Key
		copy(initial[:], key)
		data := row.Data
		if row.PublicData != nil || row.PrivateData != nil {
			if !ValidData(row.PublicData) || !ValidData(row.PrivateData) || disk.Version > 2 {
				return nil, 0, errors.New("quazal: invalid stored account data")
			}
			data = map[string]Records{f.legacy: {Public: *row.PublicData, Private: *row.PrivateData}}
		}
		rows = append(rows, Account{Name: row.Name, PID: row.PID, InitialKey: initial, Contact: row.Contact, Data: data})
	}
	return rows, disk.NextPID, nil
}

func (f *fileBackend) Commit(accounts map[string]Account, _ Account, next uint32) error {
	disk := diskStore{Version: 3, NextPID: next, Accounts: make([]diskAccount, 0, len(accounts))}
	for _, a := range accounts {
		disk.Accounts = append(disk.Accounts, diskAccount{Name: a.Name, PID: a.PID, InitialHash: hex.EncodeToString(a.InitialKey[:]), Contact: a.Contact, Data: a.Data})
	}
	sort.Slice(disk.Accounts, func(i, j int) bool { return disk.Accounts[i].PID < disk.Accounts[j].PID })
	data, err := json.MarshalIndent(disk, "", "  ")
	if err != nil {
		return err
	}
	data = append(data, '\n')
	if int64(len(data)) > fileLimit {
		return errors.New("quazal: account file would exceed its size limit")
	}
	return jsonfile.Replace(f.path, data)
}

// ReservePID keeps a server principal's PID from ever being issued to a player.
func (s *Store) ReservePID(pid uint32) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if pid == 0 || pid == GuestPID {
		return errors.New("quazal: server PID conflicts with a reserved identity")
	}
	for _, a := range s.accounts {
		if a.PID == pid {
			return errors.New("quazal: server PID conflicts with an account")
		}
	}
	s.reserved[pid] = true
	return nil
}

func (s *Store) Lookup(name string) (Account, bool) {
	canonical, err := s.Canonical(name)
	if err != nil {
		return Account{}, false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	a, ok := s.accounts[canonical]
	a.Data = cloneRecords(a.Data)
	return a, ok
}

// LookupPID returns a detached account record for authenticated game services.
func (s *Store) LookupPID(pid uint32) (Account, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, account := range s.accounts {
		if account.PID == pid {
			account.Data = cloneRecords(account.Data)
			return account, true
		}
	}
	return Account{}, false
}

// NameOf returns the account name for a PID, without copying the account (for log fields).
func (s *Store) NameOf(pid uint32) (string, bool) {
	if pid == 0 || pid == GuestPID {
		return "", false
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	for _, account := range s.accounts {
		if account.PID == pid {
			return account.Name, true
		}
	}
	return "", false
}

// UpdateData replaces one title's profile records.
func (s *Store) UpdateData(title string, pid uint32, public, private ddl.AnyData) error {
	if !ValidData(&public) || !ValidData(&private) {
		return errors.New("quazal: invalid account data")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := make(map[string]Account, len(s.accounts))
	found := false
	var changed Account
	for name, account := range s.accounts {
		if account.PID == pid {
			account.Data = cloneRecords(account.Data)
			if account.Data == nil {
				account.Data = map[string]Records{}
			}
			account.Data[title] = Records{Public: *cloneData(&public), Private: *cloneData(&private)}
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

func (s *Store) Create(name string, initial kerberos.Key) (Account, error) {
	return s.CreateWithContact(name, initial, "")
}

func (s *Store) UpdateContact(pid uint32, contact string) error {
	contact, ok := validContact(contact)
	if !ok {
		return errors.New("quazal: invalid contact")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	updated := make(map[string]Account, len(s.accounts))
	found := false
	var changed Account
	for name, account := range s.accounts {
		if account.PID == pid {
			account.Contact = contact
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
func (s *Store) CreateWithContact(name string, initial kerberos.Key, contact string) (Account, error) {
	return s.create(name, initial, contact, nil)
}

// CreateWithData creates an account and its public/private records in one
// write, for titles whose signup carries the profile (AccountManagement 25/21).
func (s *Store) CreateWithData(title, name string, initial kerberos.Key, contact string, public, private ddl.AnyData) (Account, error) {
	if !ValidData(&public) || !ValidData(&private) {
		return Account{}, errors.New("quazal: invalid account data")
	}
	return s.create(name, initial, contact, map[string]Records{title: {Public: public, Private: private}})
}

// StoredText is a client string as text storage keeps it: each invalid
// UTF-8 byte becomes U+FFFD, as encoding/json writes it, so the JSON file
// and PostgreSQL hold the same value.
func StoredText(s string) string {
	if utf8.ValidString(s) {
		return s
	}
	var b strings.Builder
	for len(s) > 0 {
		r, size := utf8.DecodeRuneInString(s)
		if r == utf8.RuneError && size == 1 {
			b.WriteString("\uFFFD")
		} else {
			b.WriteString(s[:size])
		}
		s = s[size:]
	}
	return b.String()
}

// validContact is the contact as stored (StoredText), checked against the
// 255-byte limit the loaders enforce after that conversion, so no accepted
// contact can make the store fail to load. NUL is refused.
func validContact(contact string) (string, bool) {
	contact = StoredText(contact)
	return contact, len(contact) <= 255 && strings.IndexByte(contact, 0) < 0
}

func (s *Store) create(name string, initial kerberos.Key, contact string, data map[string]Records) (Account, error) {
	contact, ok := validContact(contact)
	if !ok {
		return Account{}, errors.New("quazal: invalid contact")
	}
	canonical, err := s.Canonical(name)
	if err != nil || canonical == GuestName {
		return Account{}, ErrAccountName
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if _, exists := s.accounts[canonical]; exists {
		return Account{}, ErrAccountExists
	}
	if len(s.accounts) >= 100000 {
		return Account{}, errors.New("quazal: account capacity reached")
	}
	pid := s.nextPID
	for s.reserved[pid] {
		if pid == ^uint32(0) {
			return Account{}, errors.New("quazal: PID space exhausted")
		}
		pid++
	}
	if pid == ^uint32(0) {
		return Account{}, errors.New("quazal: PID space exhausted")
	}
	a := Account{Name: name, PID: pid, InitialKey: initial, Contact: contact, Data: cloneRecords(data)}
	updated := make(map[string]Account, len(s.accounts)+1)
	for k, v := range s.accounts {
		updated[k] = v
	}
	updated[canonical] = a
	if err := s.backend.Commit(updated, a, pid+1); err != nil {
		// A database can commit and still lose the reply, so the PID is never
		// offered again: the next signup must not land on a stored account.
		s.nextPID = pid + 1
		return Account{}, err
	}
	s.accounts = updated
	s.nextPID = pid + 1
	return a, nil
}
