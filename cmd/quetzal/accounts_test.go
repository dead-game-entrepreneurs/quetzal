package main

import (
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

func createAccounts(t *testing.T, dir string, rows ...struct{ name, password string }) {
	t.Helper()
	store, err := accounts.Open(filepath.Join(dir, "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, row := range rows {
		if _, err := store.Create(row.name, kerberos.InitialKey([]byte(row.password))); err != nil {
			t.Fatal(err)
		}
	}
}

type row = struct{ name, password string }

func writeJSON(t *testing.T, path, body string) {
	t.Helper()
	if err := os.WriteFile(path, []byte(body), 0o600); err != nil {
		t.Fatal(err)
	}
}

func readJSON(t *testing.T, path string, v any) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, v); err != nil {
		t.Fatal(err)
	}
}

// 25 to Life (the state root) keeps its accounts and PIDs. Snowblind's Ace
// becomes the same account; so does its Bee, under 25 to Life's password
// (one name is one player); Cat is new. RSV's Cat is Snowblind's Cat.
func TestTitleAccountsMergeIntoTheSharedStore(t *testing.T) {
	root := t.TempDir()
	snowblind := filepath.Join(root, "tenants", "snowblind")
	rsvpsp := filepath.Join(root, "tenants", "rsvpsp")
	createAccounts(t, root, row{"Ace", "ace secret"}, row{"Bee", "bee secret"})
	createAccounts(t, snowblind, row{"Ace", "ace secret"}, row{"Bee", "another bee"}, row{"Cat", "cat secret"})
	createAccounts(t, rsvpsp, row{"Cat", "cat secret"})
	friends := `{"version":1,"edges":[{"from":1000,"to":1002,"accepted":true},{"from":1001,"to":1000,"accepted":false}],"blocks":[]}`
	writeJSON(t, filepath.Join(snowblind, "friends.json"), friends)
	writeJSON(t, filepath.Join(rsvpsp, "stats.json"), `{"1000":{"matches":3,"seconds":60,"rounds_won":2,"stat5":0,"hits":5,"shots":9,"rating":1510,"last_change":10}}`)

	shared, err := openAccounts(root, testLog())
	if err != nil {
		t.Fatal(err)
	}
	want := map[string]uint32{"Ace": 1000, "Bee": 1001, "Cat": 1002}
	for name, pid := range want {
		a, ok := shared.Lookup(name)
		if !ok || a.PID != pid {
			t.Fatalf("%s: %+v %v", name, a, ok)
		}
	}
	if len(shared.Accounts()) != 3 {
		t.Fatalf("accounts: %d", len(shared.Accounts()))
	}
	if bee, _ := shared.Lookup("Bee"); bee.InitialKey != kerberos.InitialKey([]byte("bee secret")) {
		t.Fatal("Bee lost 25 to Life's password")
	}
	check := func() {
		t.Helper()
		var gotFriends struct {
			Edges []struct {
				From, To uint32
				Accepted bool
			}
		}
		readJSON(t, filepath.Join(snowblind, "friends.json"), &gotFriends)
		if len(gotFriends.Edges) != 2 || gotFriends.Edges[0].From != 1000 || gotFriends.Edges[0].To != 1002 || gotFriends.Edges[1].From != 1001 || gotFriends.Edges[1].To != 1000 {
			t.Fatalf("Snowblind friends %+v", gotFriends)
		}
		var stats map[string]json.RawMessage
		readJSON(t, filepath.Join(rsvpsp, "stats.json"), &stats)
		if _, ok := stats["1002"]; !ok || len(stats) != 1 {
			t.Fatalf("RSV stats keys %v", reflect.ValueOf(stats).MapKeys())
		}
		for _, dir := range []string{snowblind, rsvpsp} {
			if _, err := os.Lstat(filepath.Join(dir, "accounts.json")); !errors.Is(err, os.ErrNotExist) {
				t.Fatal("title account file kept", err)
			}
			if _, err := os.Lstat(filepath.Join(dir, backupDir, "accounts.json")); err != nil {
				t.Fatal("backup missing", err)
			}
		}
	}
	check()
	b, _ := os.ReadFile(filepath.Join(snowblind, backupDir, "friends.json"))
	if string(b) != friends {
		t.Fatal("backup is not the original state")
	}
	var report, rsvReport []mergedAccount
	readJSON(t, filepath.Join(snowblind, mergeReport), &report)
	readJSON(t, filepath.Join(rsvpsp, mergeReport), &rsvReport)
	if len(report) != 3 || report[1] != (mergedAccount{Title: "snowblind", Name: "Bee", PID: 1001, NewName: "Bee", NewPID: 1001, OtherPassword: true}) || report[0].OtherPassword || len(rsvReport) != 1 {
		t.Fatalf("report %+v %+v", report, rsvReport)
	}

	// A run that stopped before removing Snowblind's account file runs again
	// from the backup and reaches the same result.
	original, _ := os.ReadFile(filepath.Join(snowblind, backupDir, "accounts.json"))
	writeJSON(t, filepath.Join(snowblind, "accounts.json"), string(original))
	again, err := openAccounts(root, testLog())
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Accounts()) != 3 {
		t.Fatalf("rerun created accounts: %d", len(again.Accounts()))
	}
	check()
	// The rerun replaced Snowblind's report entries instead of repeating them.
	report = nil
	readJSON(t, filepath.Join(snowblind, mergeReport), &report)
	if len(report) != 3 {
		t.Fatalf("report after rerun %+v", report)
	}
}

func TestMergeRefusesDataForUnknownPIDs(t *testing.T) {
	root := t.TempDir()
	rsvpsp := filepath.Join(root, "tenants", "rsvpsp")
	createAccounts(t, root, row{"Ace", "ace secret"})
	createAccounts(t, rsvpsp, row{"Bee", "bee secret"})
	writeJSON(t, filepath.Join(rsvpsp, "stats.json"), `{"1007":{"matches":1,"seconds":1,"rounds_won":0,"stat5":0,"hits":0,"shots":0,"rating":1500,"last_change":0}}`)
	if _, err := openAccounts(root, testLog()); err == nil {
		t.Fatal("merged data for a PID the title never issued")
	}
	if _, err := os.Lstat(filepath.Join(rsvpsp, "accounts.json")); err != nil {
		t.Fatal("failed merge removed the title's account file", err)
	}
}

// TDU merges after every other title, so when one player used two
// passwords, the other title's wins; names differing only in case are one
// player.
func TestTDUMergesLast(t *testing.T) {
	root := t.TempDir()
	createAccounts(t, root, row{"Ace", "ace secret"})
	createAccounts(t, filepath.Join(root, "tenants", "tdu"), row{"DEE", "tdu secret"})
	createAccounts(t, filepath.Join(root, "tenants", "commandos"), row{"dee", "dee secret"})
	shared, err := openAccounts(root, testLog())
	if err != nil {
		t.Fatal(err)
	}
	dee, ok := shared.Lookup("Dee")
	if !ok || dee.Name != "dee" || dee.PID != 1001 || dee.InitialKey != kerberos.InitialKey([]byte("dee secret")) || len(shared.Accounts()) != 2 {
		t.Fatalf("dee %+v %v, accounts %d", dee, ok, len(shared.Accounts()))
	}
	var report []mergedAccount
	for _, title := range []string{"commandos", "tdu"} {
		var part []mergedAccount
		readJSON(t, filepath.Join(root, "tenants", title, mergeReport), &part)
		report = append(report, part...)
	}
	want := []mergedAccount{
		{Title: "commandos", Name: "dee", PID: 1000, NewName: "dee", NewPID: 1001},
		{Title: "tdu", Name: "DEE", PID: 1000, NewName: "dee", NewPID: 1001, OtherPassword: true},
	}
	if !reflect.DeepEqual(report, want) {
		t.Fatalf("report %+v", report)
	}
}

func TestEveryTitleMergesOnce(t *testing.T) {
	seen := map[string]bool{}
	for _, i := range mergeOrder() {
		seen[titles[i].key] = true
	}
	if len(seen) != len(titles)-1 || seen[accounts.LegacyTitle] || titles[mergeOrder()[len(titles)-2]].key != "tdu" {
		t.Fatalf("merge order %v", mergeOrder())
	}
}
