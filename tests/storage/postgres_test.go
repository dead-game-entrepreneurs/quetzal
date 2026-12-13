package storage_test

import (
	"bytes"
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/postgres"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/pgtest"
)

func TestMigrationsApplyOnce(t *testing.T) {
	url := pgtest.URL(t)
	for range 2 {
		db, err := postgres.Open(context.Background(), url)
		if err != nil {
			t.Fatal(err)
		}
		db.Close()
	}
}

func TestAccountsRoundTrip(t *testing.T) {
	db := pgtest.Open(t)
	store, err := accounts.OpenBackend(db.Accounts(), accounts.Global)
	if err != nil {
		t.Fatal(err)
	}
	ace, err := store.Create("Ace", kerberos.InitialKey([]byte("ace secret")))
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.CreateWithData("rsvpsp", "Bee Cee", kerberos.InitialKey([]byte("bee")), "bee@example.test",
		ddl.AnyData{Type: "Public", Payload: []byte{1}}, ddl.AnyData{Type: "Private", Payload: []byte{}}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateData("25tolife", ace.PID, ddl.AnyData{Type: "EidosAccountPublic", Payload: []byte{4, 0, 0, 0, 0, 0, 0, 0}}, ddl.AnyData{Type: "EidosAccountPrivate", Payload: []byte{2}}); err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateContact(ace.PID, "ace@example.test"); err != nil {
		t.Fatal(err)
	}
	if err := store.ChangePassword(ace.PID, kerberos.InitialKey([]byte("new secret"))); err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create("ace", kerberos.Key{}); !errors.Is(err, accounts.ErrAccountExists) {
		t.Fatalf("duplicate name: %v", err)
	}
	again, err := accounts.OpenBackend(db.Accounts(), accounts.Global)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := again.Lookup("ACE")
	records, hasRecords := got.Records("25tolife")
	if !ok || got.PID != ace.PID || got.Contact != "ace@example.test" || got.InitialKey != kerberos.InitialKey([]byte("new secret")) ||
		!hasRecords || records.Public.Type != "EidosAccountPublic" || !bytes.Equal(records.Private.Payload, []byte{2}) {
		t.Fatalf("reloaded %+v", got)
	}
	bee, ok := again.Lookup("bee cee")
	if r, has := bee.Records("rsvpsp"); !ok || !has || r.Private.Payload == nil || len(r.Private.Payload) != 0 {
		t.Fatalf("empty record body %+v", bee)
	}
	if next, _ := db.NextPID(context.Background()); next != 1002 || again.NextPID() != 1002 {
		t.Fatalf("next PID %d", next)
	}
}

func TestDocumentsAndKeys(t *testing.T) {
	db := pgtest.Open(t)
	snowblind, ttl := db.Tenant("snowblind"), db.Tenant("25tolife")
	if _, found, err := snowblind.Doc("clans").Read(64); found || err != nil {
		t.Fatalf("missing document %v %v", found, err)
	}
	if err := snowblind.Doc("clans").Replace([]byte(`{"version":1}`)); err != nil {
		t.Fatal(err)
	}
	if err := snowblind.Doc("clans").Replace([]byte(`{"version":2}`)); err != nil {
		t.Fatal(err)
	}
	data, found, err := snowblind.Doc("clans").Read(64)
	if err != nil || !found || string(data) != `{"version":2}` {
		t.Fatalf("document %q %v %v", data, found, err)
	}
	if _, _, err := snowblind.Doc("clans").Read(4); !errors.Is(err, storage.ErrUnsafe) {
		t.Fatalf("size limit: %v", err)
	}
	if _, found, _ := ttl.Doc("clans").Read(64); found {
		t.Fatal("documents leak between tenants")
	}
	var wg sync.WaitGroup
	keys := make([]kerberos.Key, 8)
	for i := range keys {
		wg.Add(1)
		go func() {
			defer wg.Done()
			key, err := snowblind.Key("principal")
			if err != nil {
				t.Error(err)
			}
			keys[i] = key
		}()
	}
	wg.Wait()
	for _, key := range keys {
		if key != keys[0] || key == (kerberos.Key{}) {
			t.Fatal("racing first calls stored different keys")
		}
	}
	if other, _ := ttl.Key("principal"); other == keys[0] {
		t.Fatal("tenants share a principal key")
	}
}

func TestLocksAreExclusiveAcrossProcesses(t *testing.T) {
	url := pgtest.URL(t)
	first, err := postgres.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer first.Close()
	second, err := postgres.Open(context.Background(), url)
	if err != nil {
		t.Fatal(err)
	}
	defer second.Close()
	release, err := first.Tenant("tdu").Lock()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := second.Tenant("tdu").Lock(); err == nil {
		t.Fatal("two processes locked one tenant")
	}
	if _, err := first.Tenant("tdu").Lock(); err == nil {
		t.Fatal("one process locked a tenant twice")
	}
	other, err := second.Tenant("wcc").Lock()
	if err != nil {
		t.Fatal(err)
	}
	other()
	release()
	again, err := second.Tenant("tdu").Lock()
	if err != nil {
		t.Fatal("lock not released", err)
	}
	again()
}

func TestImportOnlyIntoAnEmptyDatabase(t *testing.T) {
	db := pgtest.Open(t)
	ctx := context.Background()
	all := []accounts.Account{{Name: "Ace", PID: 1000, InitialKey: kerberos.Key{1}}}
	docs := []postgres.Document{{Tenant: "25tolife", Name: "community", Data: []byte(`{}`)}}
	keys := []postgres.Key{{Tenant: "25tolife", Name: "principal", Key: kerberos.Key{9}}}
	if err := db.Import(ctx, all, 1001, docs, keys); err != nil {
		t.Fatal(err)
	}
	if key, _ := db.Tenant("25tolife").Key("principal"); key != (kerberos.Key{9}) {
		t.Fatal("imported key not kept")
	}
	if err := db.Import(ctx, nil, 1000, nil, nil); !errors.Is(err, postgres.ErrNotEmpty) {
		t.Fatalf("second import: %v", err)
	}
}

// When the session holding the state locks ends, every later write fails
// and the instance is told to stop, so a successor that takes the locks is
// the only writer.
func TestLosingTheLockSessionFencesWrites(t *testing.T) {
	url := pgtest.URL(t)
	ctx := context.Background()
	db, err := postgres.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	lost := make(chan error, 1)
	db.OnLost(func(err error) { lost <- err })
	if _, err := db.Lock("accounts"); err != nil {
		t.Fatal(err)
	}
	doc := db.Tenant("snowblind").Doc("clans")
	if err := doc.Replace([]byte(`{"v":1}`)); err != nil {
		t.Fatal(err)
	}
	admin, err := pgx.Connect(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer admin.Close(ctx)
	if _, err := admin.Exec(ctx, `SELECT pg_terminate_backend(pid) FROM pg_locks WHERE locktype = 'advisory' AND granted AND pid <> pg_backend_pid() AND database = (SELECT oid FROM pg_database WHERE datname = current_database())`); err != nil {
		t.Fatal(err)
	}
	if err := doc.Replace([]byte(`{"v":2}`)); !errors.Is(err, postgres.ErrLockLost) {
		t.Fatalf("write after losing the locks: %v", err)
	}
	select {
	case err := <-lost:
		if !errors.Is(err, postgres.ErrLockLost) {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("instance not told to stop")
	}
	if data, _, err := doc.Read(64); err != nil || string(data) != `{"v":1}` {
		t.Fatalf("document %q %v", data, err)
	}
	// A successor takes the locks.
	next, err := postgres.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer next.Close()
	if _, err := next.Lock("accounts"); err != nil {
		t.Fatalf("successor could not lock: %v", err)
	}
}

// An import waits for nobody: it is refused while a running Quetzal (or
// another import) holds the account lock.
func TestImportRefusedWhileTheDatabaseIsInUse(t *testing.T) {
	url := pgtest.URL(t)
	ctx := context.Background()
	running, err := postgres.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer running.Close()
	release, err := running.Lock("accounts")
	if err != nil {
		t.Fatal(err)
	}
	importer, err := postgres.Open(ctx, url)
	if err != nil {
		t.Fatal(err)
	}
	defer importer.Close()
	if err := importer.Import(ctx, nil, 1000, nil, nil); !errors.Is(err, postgres.ErrBusy) {
		t.Fatalf("import while in use: %v", err)
	}
	release()
	if err := importer.Import(ctx, nil, 1001, nil, nil); err != nil {
		t.Fatal(err)
	}
	if c, err := importer.Contents(ctx); err != nil || c.NextPID != 1001 || c.Empty() {
		t.Fatalf("contents %+v %v", c, err)
	}
}

// A PID is never handed to another player, even if a signup committed but
// its reply was lost; the store does not offer that PID again either.
func TestStoredPIDsKeepTheirOwner(t *testing.T) {
	db := pgtest.Open(t)
	backend := db.Accounts()
	ace := accounts.Account{Name: "Ace", PID: 1000, InitialKey: kerberos.InitialKey([]byte("ace"))}
	if err := backend.Commit(nil, ace, 1001); err != nil {
		t.Fatal(err)
	}
	bee := accounts.Account{Name: "Bee", PID: 1000, InitialKey: kerberos.InitialKey([]byte("bee"))}
	if err := backend.Commit(nil, bee, 1001); !errors.Is(err, postgres.ErrPIDTaken) {
		t.Fatalf("reused PID: %v", err)
	}
	store, err := accounts.OpenBackend(backend, accounts.Global)
	if err != nil {
		t.Fatal(err)
	}
	if got, ok := store.LookupPID(1000); !ok || got.Name != "Ace" {
		t.Fatalf("PID 1000 is %+v", got)
	}
}

// Contacts keep the bytes the account file kept: invalid UTF-8 and NUL are
// stored as U+FFFD instead of failing the write.
func TestContactsWithInvalidUTF8AreStored(t *testing.T) {
	db := pgtest.Open(t)
	store, err := accounts.OpenBackend(db.Accounts(), accounts.Global)
	if err != nil {
		t.Fatal(err)
	}
	ace, err := store.Create("Ace", kerberos.InitialKey([]byte("ace")))
	if err != nil {
		t.Fatal(err)
	}
	if err := store.UpdateContact(ace.PID, "\xff\xfe@example.test"); err != nil {
		t.Fatalf("contact update: %v", err)
	}
	again, err := accounts.OpenBackend(db.Accounts(), accounts.Global)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := again.LookupPID(ace.PID); got.Contact != "\uFFFD\uFFFD@example.test" {
		t.Fatalf("contact %q", got.Contact)
	}
}

// An old account file can hold a contact with NUL, which text cannot store:
// the import drops the NUL, so the imported database still loads.
func TestImportedContactWithNULStillLoads(t *testing.T) {
	db := pgtest.Open(t)
	ctx := context.Background()
	contact := strings.Repeat("a", 254) + "\x00"
	ace := accounts.Account{Name: "Ace", PID: 1000, InitialKey: kerberos.InitialKey([]byte("ace")), Contact: contact}
	if err := db.Import(ctx, []accounts.Account{ace}, 1001, nil, nil); err != nil {
		t.Fatal(err)
	}
	store, err := accounts.OpenBackend(db.Accounts(), accounts.Global)
	if err != nil {
		t.Fatalf("imported database does not load: %v", err)
	}
	if got, _ := store.LookupPID(1000); got.Contact != strings.Repeat("a", 254) {
		t.Fatalf("contact %q", got.Contact)
	}
}

func TestNewsRoundTrip(t *testing.T) {
	db := pgtest.Open(t)
	ttl, other := db.News("25tolife"), db.News("snowblind")
	if items, err := ttl.List(); err != nil || len(items) != 0 {
		t.Fatalf("empty: %v %v", items, err)
	}
	day := time.Date(2026, 12, 12, 0, 0, 0, 0, time.UTC)
	first, err := ttl.Put(storage.NewsItem{ID: "default", Body: "Hello\nthere", UpdatedBy: "editor@example.test"})
	if err != nil || first.UpdatedAt.IsZero() {
		t.Fatal(first, err)
	}
	if _, err := ttl.Put(storage.NewsItem{ID: "french", Locale: "french", Published: day, Body: "Salut"}); err != nil {
		t.Fatal(err)
	}
	if _, err := other.Put(storage.NewsItem{ID: "default", Body: "Other title"}); err != nil {
		t.Fatal(err)
	}
	replaced, err := ttl.Put(storage.NewsItem{ID: "default", Body: "Replaced", UpdatedBy: "second@example.test"})
	if err != nil || replaced.UpdatedAt.Before(first.UpdatedAt) {
		t.Fatal(replaced, err)
	}
	items, err := ttl.List()
	if err != nil || len(items) != 2 {
		t.Fatal(items, err)
	}
	if d := items[0]; d.ID != "default" || d.Locale != "" || d.Body != "Replaced" || !d.Published.IsZero() || d.UpdatedBy != "second@example.test" {
		t.Fatalf("default %+v", d)
	}
	if f := items[1]; f.ID != "french" || f.Locale != "french" || !f.Published.Equal(day) || f.UpdatedBy != "" {
		t.Fatalf("french %+v", f)
	}
	if found, err := ttl.Delete("french"); err != nil || !found {
		t.Fatal(found, err)
	}
	if found, err := ttl.Delete("french"); err != nil || found {
		t.Fatal("second delete", found, err)
	}
	if items, _ := other.List(); len(items) != 1 || items[0].Body != "Other title" {
		t.Fatalf("other title's news %+v", items)
	}
}
