package postgres

import (
	"context"
	"errors"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

// ErrNotEmpty refuses an import into a database that already holds state.
var ErrNotEmpty = errors.New("postgres: the database already holds Quetzal state; import only into an empty one")

// Document is one tenant document to import.
type Document struct {
	Tenant, Name string
	Data         []byte
}

// Key is one tenant key to import.
type Key struct {
	Tenant, Name string
	Key          kerberos.Key
}

// Import loads a whole state directory's worth of accounts, documents and
// keys in one transaction, only into an empty database.
func (db *DB) Import(ctx context.Context, all []accounts.Account, next uint32, documents []Document, keys []Key) error {
	tx, err := db.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	var used bool
	if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM accounts) OR EXISTS (SELECT 1 FROM tenant_documents)
		OR EXISTS (SELECT 1 FROM tenant_keys) OR (SELECT next_pid FROM account_sequence) <> 1000`).Scan(&used); err != nil {
		return err
	}
	if used {
		return ErrNotEmpty
	}
	for _, a := range all {
		if err := saveAccount(ctx, tx, a); err != nil {
			return err
		}
	}
	if _, err := tx.Exec(ctx, `UPDATE account_sequence SET next_pid = $1 WHERE id = 1`, int64(next)); err != nil {
		return err
	}
	for _, d := range documents {
		if _, err := tx.Exec(ctx, `INSERT INTO tenant_documents (tenant, name, data) VALUES ($1, $2, $3)`, d.Tenant, d.Name, d.Data); err != nil {
			return err
		}
	}
	for _, k := range keys {
		if _, err := tx.Exec(ctx, `INSERT INTO tenant_keys (tenant, name, key) VALUES ($1, $2, $3)`, k.Tenant, k.Name, k.Key[:]); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}

// NextPID reports the account counter (for import checks and tests).
func (db *DB) NextPID(ctx context.Context) (uint32, error) {
	var next int64
	err := db.pool.QueryRow(ctx, `SELECT next_pid FROM account_sequence WHERE id = 1`).Scan(&next)
	return uint32(next), err
}
