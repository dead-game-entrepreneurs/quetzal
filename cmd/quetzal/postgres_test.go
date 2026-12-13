package main

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/admin"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/snowblind"
	"github.com/dead-game-entrepreneurs/quetzal/internal/state"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/postgres"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/pgtest"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/quazaltest"
)

// A state directory imports into PostgreSQL (merging Snowblind's own
// accounts first), and the server then runs from the database alone.
func TestImportedStateServesFromPostgres(t *testing.T) {
	cfg := testTenantsConfig(t)
	cfg.DatabaseURL = pgtest.URL(t)
	cfg.Games = []string{"25tolife", "snowblind"}
	t.Setenv("QUETZAL_SNOWBLIND_AUTH_PORT", "0")
	t.Setenv("QUETZAL_SNOWBLIND_SECURE_PORT", "0")
	t.Setenv("QUETZAL_SNOWBLIND_RELAY_MODE", "direct")
	root := cfg.StateDir
	sb := filepath.Join(root, "tenants", "snowblind")
	createAccounts(t, root, row{"Ace", "ace secret"})
	createAccounts(t, sb, row{"Ace", "ace secret"}, row{"Cat", "cat secret"})
	writeJSON(t, filepath.Join(sb, "friends.json"), `{"version":1,"edges":[{"from":1000,"to":1001,"accepted":true}],"blocks":[]}`)
	ttlKey, err := state.PrincipalKey(root)
	if err != nil {
		t.Fatal(err)
	}
	if err := importState(context.Background(), cfg, testLog()); err != nil {
		t.Fatal(err)
	}
	// From here on the directory is not used: empty it to prove that.
	if err := os.RemoveAll(root); err != nil {
		t.Fatal(err)
	}
	cfg.StateDir = filepath.Join(t.TempDir(), "unused")

	defs, closeTenants, err := buildTenants(cfg, testLog())
	if err != nil {
		t.Fatal(err)
	}
	defer closeTenants()
	if _, err := os.Lstat(cfg.StateDir); !os.IsNotExist(err) {
		t.Fatal("PostgreSQL mode wrote to the state directory", err)
	}
	if _, _, err := buildTenants(cfg, testLog()); err == nil {
		t.Fatal("a second instance started against the same database")
	}
	db, err := postgres.Open(context.Background(), cfg.DatabaseURL)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if key, _ := db.Tenant("25tolife").Key("principal"); key != ttlKey {
		t.Fatal("25 to Life's principal key changed on import")
	}
	friends, found, err := db.Tenant("snowblind").Doc("friends").Read(1 << 20)
	var disk struct{ Edges []struct{ From, To uint32 } }
	if err != nil || !found || json.Unmarshal(friends, &disk) != nil || len(disk.Edges) != 1 || disk.Edges[0].From != 1000 || disk.Edges[0].To != 1001 {
		t.Fatalf("Snowblind friends %s %v", friends, err)
	}
	addresses := quazaltest.Start(t, defs[1])
	tr := quazaltest.Transport{Seed: snowblind.ChecksumSeed, Payload: "plain", ImplicitSize: true}
	pid, ticket, _ := quazaltest.Login(t, addresses[0], tr, "Cat", "cat secret")
	if pid != 1001 {
		t.Fatalf("Cat's shared PID %d", pid)
	}
	quazaltest.Secure(t, addresses[1], tr, pid, ticket, 4).Register()
}

// A state file that is a symlink would be skipped and its title would start
// empty, so the import refuses it before changing anything.
func TestImportRefusesSymlinkedStateFiles(t *testing.T) {
	cfg := testTenantsConfig(t)
	cfg.DatabaseURL = pgtest.URL(t)
	root := cfg.StateDir
	rsv := filepath.Join(root, "tenants", "rsvpsp")
	createAccounts(t, root, row{"Ace", "ace secret"})
	createAccounts(t, rsv, row{"Bee", "bee secret"})
	elsewhere := filepath.Join(t.TempDir(), "friends.json")
	writeJSON(t, elsewhere, `{"friends":{},"requests":{}}`)
	if err := os.Symlink(elsewhere, filepath.Join(rsv, "friends.json")); err != nil {
		t.Fatal(err)
	}
	if err := importState(context.Background(), cfg, testLog()); err == nil || !strings.Contains(err.Error(), "symlink") {
		t.Fatalf("import with a symlinked state file: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(rsv, "accounts.json")); err != nil {
		t.Fatal("the refused import merged accounts anyway", err)
	}
}

// An empty database over a state directory that holds state is a lost or
// recreated volume, not a new installation: the server refuses to start
// rather than begin again with no accounts. A new installation starts.
func TestEmptyDatabaseRefusesToStartOverEarlierState(t *testing.T) {
	cfg := testTenantsConfig(t)
	cfg.DatabaseURL = pgtest.URL(t)
	_, closeTenants, err := buildTenants(cfg, testLog())
	if err != nil {
		t.Fatal("a new installation did not start:", err)
	}
	closeTenants()

	cfg.DatabaseURL = pgtest.URL(t)
	createAccounts(t, cfg.StateDir, row{"Ace", "ace secret"})
	_, _, err = buildTenants(cfg, testLog())
	if err == nil || !strings.Contains(err.Error(), "database is empty") {
		t.Fatal("started on an empty database over earlier state:", err)
	}
	if err := importState(context.Background(), cfg, testLog()); err != nil {
		t.Fatal(err)
	}
	_, closeTenants, err = buildTenants(cfg, testLog())
	if err != nil {
		t.Fatal("refused the imported database:", err)
	}
	closeTenants()
}

// With PostgreSQL, 25 to Life's message of the day is stored in the database
// and survives a restart.
func TestMessageOfDayPersistsInPostgres(t *testing.T) {
	cfg := testTenantsConfig(t)
	cfg.DatabaseURL = pgtest.URL(t)
	defs, closeTenants, err := buildTenants(cfg, testLog())
	if err != nil {
		t.Fatal(err)
	}
	if _, err := defs[0].Admin.News.Put("default", admin.NewsInput{Body: "Stored"}, "editor@example.test"); err != nil {
		t.Fatal(err)
	}
	closeTenants()
	defs, closeTenants, err = buildTenants(cfg, testLog())
	if err != nil {
		t.Fatal(err)
	}
	defer closeTenants()
	items, err := defs[0].Admin.News.List()
	if err != nil || len(items) != 1 || items[0].Body != "Stored" || *items[0].UpdatedBy != "editor@example.test" {
		t.Fatalf("after restart: %+v %v", items, err)
	}
}
