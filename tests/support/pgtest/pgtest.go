// Package pgtest gives tests a clean PostgreSQL database. Tests that use it
// skip unless QUETZAL_TEST_DATABASE_URL is set; scripts/test-postgres starts
// a disposable server and runs packages one at a time (they share it).
//
// Each test gets a database it creates and drops itself, so a misdirected URL
// never touches existing data: the URL's role only needs CREATEDB.
package pgtest

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"net/url"
	"os"
	"testing"

	"github.com/jackc/pgx/v5"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/postgres"
)

// URL returns the URL of a new, empty database dropped after the test.
func URL(t testing.TB) string {
	t.Helper()
	server := os.Getenv("QUETZAL_TEST_DATABASE_URL")
	if server == "" {
		t.Skip("QUETZAL_TEST_DATABASE_URL is not set (run scripts/test-postgres)")
	}
	target, err := url.Parse(server)
	if err != nil || (target.Scheme != "postgres" && target.Scheme != "postgresql") {
		t.Fatal("QUETZAL_TEST_DATABASE_URL must be a postgres:// URL")
	}
	suffix := make([]byte, 8)
	if _, err := rand.Read(suffix); err != nil {
		t.Fatal(err)
	}
	name := "quetzal_test_" + hex.EncodeToString(suffix)
	ctx := context.Background()
	conn, err := pgx.Connect(ctx, server)
	if err != nil {
		t.Fatal(err)
	}
	defer conn.Close(ctx)
	if _, err := conn.Exec(ctx, "CREATE DATABASE "+name); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		conn, err := pgx.Connect(ctx, server)
		if err != nil {
			t.Error(err)
			return
		}
		defer conn.Close(ctx)
		if _, err := conn.Exec(ctx, "DROP DATABASE IF EXISTS "+name+" WITH (FORCE)"); err != nil {
			t.Error(err)
		}
	})
	// A dbname or database query setting would override the path.
	query := target.Query()
	query.Del("dbname")
	query.Del("database")
	target.RawQuery = query.Encode()
	target.Path = "/" + name
	test := target.String()
	check, err := pgx.Connect(ctx, test)
	if err != nil {
		t.Fatal(err)
	}
	defer check.Close(ctx)
	var current string
	if err := check.QueryRow(ctx, `SELECT current_database()`).Scan(&current); err != nil || current != name {
		t.Fatalf("test URL reaches database %q, not the one this test created (%v)", current, err)
	}
	return test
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
