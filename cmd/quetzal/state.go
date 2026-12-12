package main

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"os"
	"path/filepath"
	"strings"

	"github.com/dead-game-entrepreneurs/quetzal/internal/app"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/postgres"
)

// stateBackend is where tenants keep their state: PostgreSQL in production,
// or the state directory (tests, QUETZAL_STORAGE=files).
type stateBackend interface {
	// accounts locks and opens the shared account store.
	accounts(log *slog.Logger) (*accounts.Store, func(), error)
	tenant(key string) storage.Tenant
	// news is a tenant's news items (docs/admin-api.md).
	news(key string) storage.News
	// lock takes a tenant's exclusive lock.
	lock(key string) (func(), error)
	close()
}

func openBackend(ctx context.Context, cfg app.Config, lost func(error)) (stateBackend, error) {
	if cfg.DatabaseURL == "" {
		return files{cfg.StateDir}, nil
	}
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return nil, err
	}
	if lost != nil {
		db.OnLost(lost)
	}
	return database{db}, nil
}

type files struct{ root string }

func (f files) accounts(log *slog.Logger) (*accounts.Store, func(), error) {
	release, err := storage.Dir(f.root).Lock()
	if err != nil {
		return nil, nil, err
	}
	store, err := openAccounts(f.root, log)
	if err != nil {
		release()
		return nil, nil, err
	}
	return store, release, nil
}

func (f files) tenant(key string) storage.Tenant { return storage.Dir(tenantStateDir(f.root, key)) }

// News needs PostgreSQL to persist; file storage keeps it until exit.
func (files) news(string) storage.News { return storage.NewMemoryNews() }

// The state root's lock, taken for the account store, also covers 25 to Life.
func (f files) lock(key string) (func(), error) {
	if tenantStateDir(f.root, key) == f.root {
		return func() {}, nil
	}
	return f.tenant(key).Lock()
}

func (files) close() {}

type database struct{ db *postgres.DB }

func (d database) accounts(*slog.Logger) (*accounts.Store, func(), error) {
	release, err := d.db.Lock("accounts")
	if err != nil {
		return nil, nil, err
	}
	store, err := accounts.OpenBackend(d.db.Accounts(), accounts.Global)
	if err != nil {
		release()
		return nil, nil, err
	}
	return store, release, nil
}

func (d database) tenant(key string) storage.Tenant { return d.db.Tenant(key) }
func (d database) news(key string) storage.News     { return d.db.News(key) }
func (d database) lock(key string) (func(), error)  { return d.db.Tenant(key).Lock() }
func (d database) close()                           { d.db.Close() }

// refuseEmptyOverState stops a server whose database is empty while the state
// directory still holds state: a lost or recreated database volume would
// otherwise start every title over with no accounts, new keys and reused PIDs.
// A new installation has an empty state directory and starts.
func refuseEmptyOverState(ctx context.Context, db *postgres.DB, root string) error {
	held, err := db.Contents(ctx)
	if err != nil || !held.Empty() {
		return err
	}
	for _, t := range titles {
		dir := tenantStateDir(root, t.key)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if !entry.IsDir() && (strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".key")) {
				return fmt.Errorf("storage: the PostgreSQL database is empty but %s holds earlier state; restore the latest database backup (docs/deployment.md#automatic-deployment), or run -import-state if this is the first move to PostgreSQL", filepath.Join(dir, name))
			}
		}
	}
	return nil
}

// importState copies a state directory into an empty PostgreSQL database
// (refused before anything changes if the database holds state): it first
// merges any title's own accounts into the shared store (as a
// file-based start would), then imports the accounts, every title's state
// documents and keys in one transaction. The directory is left as it was
// after the merge and serves as the backup.
func importState(ctx context.Context, cfg app.Config, log *slog.Logger) error {
	db, err := postgres.Open(ctx, cfg.DatabaseURL)
	if err != nil {
		return err
	}
	defer db.Close()
	// Refuse a database that already holds state before the account merge
	// changes anything in the state directory.
	held, err := db.Contents(ctx)
	if err != nil {
		return err
	}
	if !held.Empty() {
		return fmt.Errorf("%w (it holds %d accounts, %d documents and %d keys; compare them with the state directory to check an earlier import)", postgres.ErrNotEmpty, held.Accounts, held.Documents, held.Keys)
	}
	if err := checkStateEntries(cfg.StateDir); err != nil {
		return err
	}
	source := files{cfg.StateDir}
	store, release, err := source.accounts(log)
	if err != nil {
		return err
	}
	defer release()
	var documents []postgres.Document
	var keys []postgres.Key
	for _, t := range titles {
		dir := tenantStateDir(cfg.StateDir, t.key)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if !entry.Type().IsRegular() {
				continue
			}
			switch {
			case strings.HasSuffix(name, ".json") && name != "accounts.json" && name != mergeReport:
				data, found, err := storage.File(filepath.Join(dir, name)).Read(64 << 20)
				if err != nil || !found {
					return fmtErr(dir, name, err)
				}
				documents = append(documents, postgres.Document{Tenant: t.key, Name: strings.TrimSuffix(name, ".json"), Data: data})
			case strings.HasSuffix(name, ".key"):
				data, found, err := storage.File(filepath.Join(dir, name)).Read(64)
				if err != nil || !found || len(data) != len(kerberos.Key{}) {
					return fmtErr(dir, name, err)
				}
				var key kerberos.Key
				copy(key[:], data)
				keys = append(keys, postgres.Key{Tenant: t.key, Name: strings.TrimSuffix(name, ".key"), Key: key})
			}
		}
	}
	all := store.Accounts()
	if err := db.Import(ctx, all, store.NextPID(), documents, keys); err != nil {
		return err
	}
	log.Info("state imported into PostgreSQL", "accounts", len(all), "documents", len(documents), "keys", len(keys))
	return nil
}

// checkStateEntries refuses a state file that is a symlink or other special
// file, which the import would otherwise skip (and a title would then start
// empty), before the account merge changes anything.
func checkStateEntries(root string) error {
	for _, t := range titles {
		dir := tenantStateDir(root, t.key)
		entries, err := os.ReadDir(dir)
		if os.IsNotExist(err) {
			continue
		}
		if err != nil {
			return err
		}
		for _, entry := range entries {
			name := entry.Name()
			if entry.IsDir() || entry.Type().IsRegular() || !(strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".key")) {
				continue
			}
			return fmt.Errorf("import %s: a symlink or special file, not a regular file; replace it with the file it points to and run the import again", filepath.Join(dir, name))
		}
	}
	return nil
}

func fmtErr(dir, name string, err error) error {
	if err == nil {
		err = errors.New("unreadable or malformed")
	}
	return fmt.Errorf("import %s: %w", filepath.Join(dir, name), err)
}
