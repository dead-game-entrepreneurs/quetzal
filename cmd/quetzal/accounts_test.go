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
// has the same password and becomes the same account; its Bee belongs to
// someone else and is renamed; Cat is new. RSV's Cat is Snowblind's Cat.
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
	want := map[string]uint32{"Ace": 1000, "Bee": 1001, "Bee_psb": 1002, "Cat": 1003}
	for name, pid := range want {
		a, ok := shared.Lookup(name)
		if !ok || a.PID != pid {
			t.Fatalf("%s: %+v %v", name, a, ok)
		}
	}
	if bee, _ := shared.Lookup("Bee"); bee.InitialKey != kerberos.InitialKey([]byte("bee secret")) {
		t.Fatal("25 to Life's Bee lost the name")
	}
	if renamed, _ := shared.Lookup("Bee_psb"); renamed.InitialKey != kerberos.InitialKey([]byte("another bee")) {
		t.Fatal("Snowblind's Bee kept a different password")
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
		if len(gotFriends.Edges) != 2 || gotFriends.Edges[0].From != 1000 || gotFriends.Edges[0].To != 1003 || gotFriends.Edges[1].From != 1002 || gotFriends.Edges[1].To != 1000 {
			t.Fatalf("Snowblind friends %+v", gotFriends)
		}
		var stats map[string]json.RawMessage
		readJSON(t, filepath.Join(rsvpsp, "stats.json"), &stats)
		if _, ok := stats["1003"]; !ok || len(stats) != 1 {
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
	var report []mergedAccount
	readJSON(t, filepath.Join(root, mergeReport), &report)
	if len(report) != 4 || report[1] != (mergedAccount{Title: "snowblind", Name: "Bee", PID: 1001, NewName: "Bee_psb", NewPID: 1002}) {
		t.Fatalf("report %+v", report)
	}

	// A run that stopped before removing Snowblind's account file runs again
	// from the backup and reaches the same result.
	original, _ := os.ReadFile(filepath.Join(snowblind, backupDir, "accounts.json"))
	writeJSON(t, filepath.Join(snowblind, "accounts.json"), string(original))
	again, err := openAccounts(root, testLog())
	if err != nil {
		t.Fatal(err)
	}
	if len(again.Accounts()) != 4 {
		t.Fatalf("rerun created accounts: %d", len(again.Accounts()))
	}
	check()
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

// A player whose name 25 to Life already gives someone else, and who uses
// the same second password in Commandos and Snowblind, gets one renamed
// account, not one per title.
func TestSecondPasswordSharedAcrossTitlesMergesOnce(t *testing.T) {
	root := t.TempDir()
	commandos := filepath.Join(root, "tenants", "commandos")
	snowblind := filepath.Join(root, "tenants", "snowblind")
	createAccounts(t, root, row{"Ace", "ace secret"})
	createAccounts(t, commandos, row{"Ace", "second secret"})
	createAccounts(t, snowblind, row{"Ace", "second secret"}, row{"Ace_csf", "squatter"})
	shared, err := openAccounts(root, testLog())
	if err != nil {
		t.Fatal(err)
	}
	names := map[string]uint32{}
	for _, a := range shared.Accounts() {
		names[a.Name] = a.PID
	}
	// Snowblind's own Ace_csf was merged after Commandos created that name
	// for its Ace, so it is the one renamed.
	if len(names) != 3 || names["Ace"] != 1000 || names["Ace_csf"] != 1001 || names["Ace_csf_psb"] != 1002 {
		t.Fatalf("accounts %v", names)
	}
	if a, _ := shared.Lookup("Ace_csf"); a.InitialKey != kerberos.InitialKey([]byte("second secret")) {
		t.Fatal("Ace_csf is not the second-password account")
	}
	var report []mergedAccount
	readJSON(t, filepath.Join(root, mergeReport), &report)
	want := []mergedAccount{
		{Title: "commandos", Name: "Ace", PID: 1000, NewName: "Ace_csf", NewPID: 1001},
		{Title: "snowblind", Name: "Ace", PID: 1000, NewName: "Ace_csf", NewPID: 1001},
		{Title: "snowblind", Name: "Ace_csf", PID: 1001, NewName: "Ace_csf_psb", NewPID: 1002},
	}
	if !reflect.DeepEqual(report, want) {
		t.Fatalf("report %+v", report)
	}
}
