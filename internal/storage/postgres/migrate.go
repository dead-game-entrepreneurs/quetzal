package postgres

import (
	"context"
	"embed"
	"fmt"
	"strconv"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"
)

// Migrations are applied in filename order; each name starts with its version
// number (0001_state.sql, 0002_..., with no gaps).
//
//go:embed migrations/*.sql
var migrations embed.FS

// migrationLock is the pg_advisory_xact_lock key that serializes migrations
// across processes sharing one database ("quet" in ASCII).
const migrationLock = 0x71756574

type migration struct {
	version int
	name    string
}

func migrationList() ([]migration, error) {
	entries, err := migrations.ReadDir("migrations")
	if err != nil {
		return nil, err
	}
	list := make([]migration, 0, len(entries))
	for i, entry := range entries {
		version, err := strconv.Atoi(strings.SplitN(entry.Name(), "_", 2)[0])
		if err != nil {
			return nil, fmt.Errorf("postgres: migration %s: bad version prefix", entry.Name())
		}
		if version != i+1 {
			return nil, fmt.Errorf("postgres: migration %s: expected version %d", entry.Name(), i+1)
		}
		list = append(list, migration{version, entry.Name()})
	}
	return list, nil
}

// migrate applies every pending migration and its version record in one
// transaction. The advisory lock also serializes first startup when several
// processes share one database. A database migrated by a newer binary is
// refused rather than run against an older schema.
func migrate(ctx context.Context, pool *pgxpool.Pool) error {
	list, err := migrationList()
	if err != nil {
		return err
	}
	tx, err := pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `SELECT pg_advisory_xact_lock($1)`, int64(migrationLock)); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `CREATE TABLE IF NOT EXISTS quetzal_migrations (
		version integer PRIMARY KEY, applied_at timestamptz NOT NULL DEFAULT now())`); err != nil {
		return err
	}
	var current int
	if err = tx.QueryRow(ctx, `SELECT coalesce(max(version), 0) FROM quetzal_migrations`).Scan(&current); err != nil {
		return err
	}
	if current > len(list) {
		return fmt.Errorf("postgres: database schema version %d is newer than this binary (%d)", current, len(list))
	}
	for _, m := range list[current:] {
		sql, err := migrations.ReadFile("migrations/" + m.name)
		if err != nil {
			return err
		}
		if _, err = tx.Exec(ctx, string(sql)); err != nil {
			return fmt.Errorf("postgres: migration %s: %w", m.name, err)
		}
		if _, err = tx.Exec(ctx, `INSERT INTO quetzal_migrations (version) VALUES ($1)`, m.version); err != nil {
			return err
		}
	}
	return tx.Commit(ctx)
}
