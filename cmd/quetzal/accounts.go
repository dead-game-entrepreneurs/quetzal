package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/dead-game-entrepreneurs/quetzal/internal/state"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/jsonfile"
)

// backupDir holds a tenant's state exactly as it was before its accounts
// merged into the shared store. The migration always reads from it, so a
// run that stops part way can simply run again.
const backupDir = "pre-global-accounts"

// mergeReport lists every account a migration moved, for operators.
const mergeReport = "account-merge.json"

type mergedAccount struct {
	Title   string `json:"title"`
	Name    string `json:"name"`
	PID     uint32 `json:"pid"`
	NewName string `json:"new_name"`
	NewPID  uint32 `json:"new_pid"`
	// OtherPassword marks a player who joined an account another title
	// created with a different password, which they must use from now on.
	OtherPassword bool `json:"other_password,omitempty"`
}

// mergeLast names titles whose accounts merge after every other title's, so
// that when one player used different passwords, another title's wins. TDU
// barely works outside tests, so its passwords are the least used.
var mergeLast = map[string]bool{"tdu": true}

// mergeOrder is the order titles' accounts merge in: title order, except
// mergeLast titles go last. 25 to Life, the shared store itself, comes first.
func mergeOrder() []int {
	var first, last []int
	for i, t := range titles {
		switch {
		case t.key == accounts.LegacyTitle:
		case mergeLast[t.key]:
			last = append(last, i)
		default:
			first = append(first, i)
		}
	}
	return append(first, last...)
}

// openAccounts opens the one account store every title shares, at the state
// root (25 to Life's file before accounts became global, so its PIDs stay),
// after merging any title's remaining pre-global accounts.json into it.
// Every known title is merged, enabled or not, so that enabling one later
// cannot bring back a separate namespace. The caller holds the root lock.
func openAccounts(root string, log *slog.Logger) (*accounts.Store, error) {
	shared, err := accounts.OpenGlobal(filepath.Join(root, "accounts.json"))
	if err != nil {
		return nil, fmt.Errorf("shared accounts: %w", err)
	}
	for _, i := range mergeOrder() {
		t := titles[i]
		dir := tenantStateDir(root, t.key)
		live := filepath.Join(dir, "accounts.json")
		if _, err := os.Lstat(live); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return nil, err
		}
		lock, err := state.Lock(dir)
		if err != nil {
			return nil, fmt.Errorf("tenant %s state: %w", t.key, err)
		}
		merged, err := mergeTitle(shared, t.key, t.suffix, dir, filepath.Join(root, mergeReport), t.remap)
		_ = lock.Close()
		if err != nil {
			return nil, fmt.Errorf("tenant %s account merge (state left untouched in %s): %w", t.key, filepath.Join(dir, backupDir), err)
		}
		renamed, otherPassword := 0, 0
		for _, a := range merged {
			if !strings.EqualFold(a.NewName, a.Name) {
				renamed++
				log.Warn("account renamed in shared store", "tenant", t.key, "name", a.Name, "new_name", a.NewName, "pid", a.PID, "new_pid", a.NewPID)
			}
			if a.OtherPassword {
				otherPassword++
				log.Warn("account merged under another title's password", "tenant", t.key, "name", a.Name, "new_name", a.NewName, "pid", a.PID, "new_pid", a.NewPID)
			}
		}
		log.Info("tenant accounts merged into shared store", "tenant", t.key, "accounts", len(merged), "renamed", renamed, "other_password", otherPassword)
	}
	return shared, nil
}

// mergeTitle merges one title's accounts and re-keys its saved data. It
// reads only the backup, writes the shared store, the title's live data
// files and its entries in the report, and removes the live accounts.json
// last, which marks it done.
func mergeTitle(shared *accounts.Store, title, suffix, dir, report string, remap func(dir, backup string, old *accounts.Store, m accounts.Remap) error) ([]mergedAccount, error) {
	backup := filepath.Join(dir, backupDir)
	if err := ensureBackup(dir, backup); err != nil {
		return nil, err
	}
	old, err := accounts.OpenTitleFile(filepath.Join(backup, "accounts.json"), accounts.Global, title)
	if err != nil {
		return nil, err
	}
	m := accounts.Remap{PIDs: map[uint32]uint32{}, Names: map[string]string{}}
	var merged []mergedAccount
	claimed := map[uint32]bool{}
	for _, a := range old.Accounts() {
		into, err := shared.Merge(title, suffix, a, claimed)
		if err != nil {
			return nil, fmt.Errorf("account %q: %w", a.Name, err)
		}
		claimed[into.PID] = true
		m.PIDs[a.PID] = into.PID
		if into.Name != a.Name {
			m.Names[a.Name] = into.Name
		}
		merged = append(merged, mergedAccount{Title: title, Name: a.Name, PID: a.PID, NewName: into.Name, NewPID: into.PID, OtherPassword: into.InitialKey != a.InitialKey})
	}
	if remap != nil {
		if err := remap(dir, backup, old, m); err != nil {
			return nil, err
		}
	}
	if err := writeReport(report, title, merged); err != nil {
		return nil, err
	}
	if err := os.Remove(filepath.Join(dir, "accounts.json")); err != nil {
		return nil, err
	}
	return merged, nil
}

// ensureBackup copies every state file in dir (keys and locks excepted) into
// backup once, through a temporary directory renamed into place.
func ensureBackup(dir, backup string) error {
	if _, err := os.Lstat(filepath.Join(backup, "accounts.json")); err == nil {
		return nil
	}
	temporary := backup + ".partial"
	if err := os.RemoveAll(temporary); err != nil {
		return err
	}
	if err := os.Mkdir(temporary, 0o700); err != nil {
		return err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if !entry.Type().IsRegular() || !strings.HasSuffix(name, ".json") {
			continue
		}
		if err := copyPrivate(filepath.Join(dir, name), filepath.Join(temporary, name)); err != nil {
			return err
		}
	}
	return os.Rename(temporary, backup)
}

func copyPrivate(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.OpenFile(dst, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	if _, err = io.Copy(out, in); err == nil {
		err = out.Sync()
	}
	if closeErr := out.Close(); err == nil {
		err = closeErr
	}
	return err
}

// writeReport replaces the title's entries in the report with merged, so a
// retry after an interrupted merge neither loses nor repeats them.
func writeReport(path, title string, merged []mergedAccount) error {
	var report []mergedAccount
	if _, err := jsonfile.Load(path, 64<<20, &report); err != nil {
		return fmt.Errorf("%s: %w", mergeReport, err)
	}
	kept := report[:0]
	for _, entry := range report {
		if entry.Title != title {
			kept = append(kept, entry)
		}
	}
	data, err := json.MarshalIndent(append(kept, merged...), "", "  ")
	if err != nil {
		return err
	}
	return jsonfile.Replace(path, append(data, '\n'))
}
