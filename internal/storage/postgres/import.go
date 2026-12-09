package postgres

import (
	"context"
	"errors"
	"fmt"

	"github.com/jackc/pgx/v5"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

// ErrNotEmpty refuses an import into a database that already holds state.
var ErrNotEmpty = errors.New("postgres: the database already holds Quetzal state; import only into an empty one")

// ErrBusy refuses an import while another import or a running Quetzal holds
// the database's account lock.
var ErrBusy = errors.New("postgres: another import or a running Quetzal is using this database")

// Contents counts what a database holds, so an operator can check an import
// that was interrupted before it reported success.
type Contents struct {
	Accounts, Documents, Keys int
	NextPID                   uint32
}

// Empty reports whether nothing has been stored yet.
func (c Contents) Empty() bool {
	return c.Accounts == 0 && c.Documents == 0 && c.Keys == 0 && c.NextPID == 1000
}

// Contents counts the stored accounts, documents and keys.
func (db *DB) Contents(ctx context.Context) (Contents, error) {
	return contents(ctx, db.pool)
}

func contents(ctx context.Context, q interface {
	QueryRow(context.Context, string, ...any) pgx.Row
}) (Contents, error) {
	var c Contents
	var next int64
	err := q.QueryRow(ctx, `SELECT (SELECT count(*) FROM accounts), (SELECT count(*) FROM tenant_documents),
		(SELECT count(*) FROM tenant_keys), (SELECT next_pid FROM account_sequence WHERE id = 1)`).Scan(&c.Accounts, &c.Documents, &c.Keys, &next)
	c.NextPID = uint32(next)
	return c, err
}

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
	// The account lock, which a running Quetzal holds for its session, is
	// held until commit: two imports cannot both find the database empty.
	var owned bool
	if err := tx.QueryRow(ctx, `SELECT pg_try_advisory_xact_lock(hashtextextended('quetzal/' || $1, 0))`, "accounts").Scan(&owned); err != nil {
		return err
	}
	if !owned {
		return ErrBusy
	}
	held, err := contents(ctx, tx)
	if err != nil {
		return err
	}
	if !held.Empty() {
		return fmt.Errorf("%w (it holds %d accounts, %d documents and %d keys)", ErrNotEmpty, held.Accounts, held.Documents, held.Keys)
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
