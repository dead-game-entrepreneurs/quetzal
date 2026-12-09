package accounts

import (
	"path/filepath"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
)

// A name is one player whatever the password, except that two accounts of
// one title never become one.
func TestMergeJoinsByNameButNotTwiceFromOneTitle(t *testing.T) {
	store, err := OpenGlobal(filepath.Join(t.TempDir(), "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	ace, err := store.Create("Ace", kerberos.InitialKey([]byte("ace")))
	if err != nil {
		t.Fatal(err)
	}
	claimed := map[uint32]bool{}
	first, err := store.Merge("tdu", "tdu", Account{Name: "ACE", PID: 1000, InitialKey: kerberos.InitialKey([]byte("other"))}, claimed)
	if err != nil || first.PID != ace.PID || first.Name != "Ace" || first.InitialKey != ace.InitialKey {
		t.Fatalf("first %+v %v", first, err)
	}
	claimed[first.PID] = true
	second, err := store.Merge("tdu", "tdu", Account{Name: "ace", PID: 1001, InitialKey: kerberos.InitialKey([]byte("third"))}, claimed)
	if err != nil || second.Name != "ace_tdu" || second.PID == ace.PID || second.InitialKey != kerberos.InitialKey([]byte("third")) {
		t.Fatalf("second %+v %v", second, err)
	}
}
