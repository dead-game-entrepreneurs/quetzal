package storage_test

import (
	"bytes"
	"context"
	"errors"
	"sync"
	"testing"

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
