// Package pgtest gives tests a clean PostgreSQL database. Tests that use it
// skip unless QUETZAL_TEST_DATABASE_URL is set; scripts/test-postgres starts
// a disposable server and runs packages one at a time (they share it).
package pgtest

import (
	"context"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/postgres"
)

// URL returns the test database URL after emptying the database.
func URL(t testing.TB) string {
	t.Helper()
	url := os.Getenv("QUETZAL_TEST_DATABASE_URL")
	if url == "" {
		t.Skip("QUETZAL_TEST_DATABASE_URL is not set (run scripts/test-postgres)")
	}
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, `DROP SCHEMA public CASCADE; CREATE SCHEMA public`); err != nil {
		t.Fatal(err)
	}
	return url
}

// Open returns a migrated, empty database closed at the end of the test.
func Open(t testing.TB) *postgres.DB {
	t.Helper()
	db, err := postgres.Open(context.Background(), URL(t))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(db.Close)
	return db
}
