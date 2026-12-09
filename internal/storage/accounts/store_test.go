// Adapted from sibling tdu-server; title differences are documented in docs/games/25tolife/analysis.md.
package accounts

import (
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
)

func TestStorePrivateAtomicAndValidation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.json")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	key := kerberos.Key{1, 2, 3}
	for _, name := range []string{"guest", "Guest", "ab", "bad name", "bad\x00name", "sixteenlettersxxx"} {
		if _, err := store.Create(name, key); !errors.Is(err, ErrAccountName) {
			t.Fatalf("name %q: %v", name, err)
		}
	}
	first, err := store.Create("Driver", key)
	if err != nil || first.PID != 1000 {
		t.Fatal(first, err)
	}
	if _, err := store.Create("DRIVER", key); !errors.Is(err, ErrAccountExists) {
		t.Fatal("case duplicate")
	}
	if err := store.ReservePID(1001); err != nil {
		t.Fatal(err)
	}
	second, err := store.Create("Second", key)
	if err != nil || second.PID != 1002 {
		t.Fatal("reserved PID not skipped")
	}
	entries, err := os.ReadDir(filepath.Dir(path))
	if err != nil || len(entries) != 1 {
		t.Fatal("temporary files were left behind")
	}
	if err := os.Chmod(path, 0644); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(path); err == nil {
		t.Fatal("loaded world-readable account hashes")
	}
}
func TestStoreFailedWriteDoesNotPublishAccount(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "accounts.json")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.Chmod(dir, 0500); err != nil {
		t.Fatal(err)
	}
	defer os.Chmod(dir, 0700)
	if _, err := store.Create("Driver", kerberos.Key{}); err == nil {
		t.Fatal("unexpected persistent write success")
	}
	if _, ok := store.Lookup("Driver"); ok {
		t.Fatal("failed write published an account")
	}
}
func TestStoreRejectsCorruptionAndLinks(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "accounts.json")
	for _, data := range []string{
		`{"version":4,"next_pid":1000,"accounts":[]}`,
		`{"version":3,"next_pid":1001,"accounts":[{"name":"Player","pid":1000,"initial_hash":"00000000000000000000000000000000","public_data":{"type":"P","payload":"AQ=="},"private_data":{"type":"Q","payload":"AQ=="}}]}`,
		`{"version":1,"next_pid":1000,"accounts":[],"unknown":true}`,
		`{"version":1,"next_pid":1000,"accounts":[]} {}`,
		`{"version":1,"next_pid":1001,"accounts":[{"name":"Player","pid":1000,"initial_hash":"bad"}]}`,
	} {
		if err := os.WriteFile(path, []byte(data), 0600); err != nil {
			t.Fatal(err)
		}
		if _, err := Open(path); err == nil {
			t.Fatal("loaded corrupt account store")
		}
	}
	link := filepath.Join(dir, "link.json")
	if err := os.Symlink(path, link); err != nil {
		t.Fatal(err)
	}
	if _, err := Open(link); err == nil {
		t.Fatal("followed account symlink")
	}
}

func TestContactAndPIDLookupPreserveProfileIsolation(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.json")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, err := store.CreateWithContact("ContactUser", kerberos.Key{1}, "test@example.test")
	if err != nil {
		t.Fatal(err)
	}
	loaded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := loaded.LookupPID(a.PID)
	if !ok || got.Name != a.Name || got.Contact != "test@example.test" || got.InitialKey != a.InitialKey {
		t.Fatal("contact/identity persistence")
	}
}

func TestInnerSpaceNamePolicy(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.json")
	store, err := OpenWithNames(path, NamePolicy{InnerSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	key := kerberos.Key{1, 2, 3}
	for _, name := range []string{" Card", "Card ", "   ", "a\tb", "ab", "guest", "sixteen letters!"} {
		if _, err := store.Create(name, key); !errors.Is(err, ErrAccountName) {
			t.Fatalf("name %q: %v", name, err)
		}
	}
	for _, name := range []string{"Card Shark", "a  b", "Mr X Y Z"} {
		if _, err := store.Create(name, key); err != nil {
			t.Fatalf("name %q: %v", name, err)
		}
	}
	if _, err := store.Create("card shark", key); !errors.Is(err, ErrAccountExists) {
		t.Fatal("case-insensitive duplicate with a space")
	}
	if a, ok := store.Lookup("CARD SHARK"); !ok || a.Name != "Card Shark" {
		t.Fatal("lookup of a name with a space")
	}
	// The policy also governs names loaded from disk.
	reopened, err := OpenWithNames(path, NamePolicy{InnerSpaces: true})
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := reopened.Lookup("Card Shark"); !ok {
		t.Fatal("stored name lost on reopen")
	}
	if _, err := Open(path); err == nil {
		t.Fatal("default policy accepted a stored name with a space")
	}
}

func TestLegacyAccountMigrationPreservesCredentials(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.json")
	key := kerberos.Key{7}
	disk := diskStore{Version: 1, NextPID: 1001, Accounts: []diskAccount{{Name: "Legacy", PID: 1000, InitialHash: hex.EncodeToString(key[:])}}}
	b, _ := json.Marshal(disk)
	if err := os.WriteFile(path, b, 0600); err != nil {
		t.Fatal(err)
	}
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	err = store.UpdateData(LegacyTitle, 1000, ddl.AnyData{Type: "Public", Payload: []byte{1}}, ddl.AnyData{Type: "Private", Payload: []byte{2}})
	if err != nil {
		t.Fatal(err)
	}
	reloaded, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	a, _ := reloaded.Lookup("Legacy")
	if a.PID != 1000 || a.InitialKey != key {
		t.Fatal("migration changed identity or password hash")
	}
	b, err = os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(b, &disk); err != nil || disk.Version != 3 || len(disk.Accounts) != 1 || disk.Accounts[0].Data[LegacyTitle].Public.Type != "Public" || disk.Accounts[0].PublicData != nil {
		t.Fatal("migration did not write version 3 with the legacy records under LegacyTitle")
	}
}

// A write that would make the file too large to load is refused, and the
// store keeps its previous state.
func TestPersistRefusesAnUnloadableFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.json")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := store.Create("Ace", kerberos.InitialKey([]byte("ace"))); err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	saved := fileLimit
	t.Cleanup(func() { fileLimit = saved })
	fileLimit = info.Size() + 10
	if _, err := store.Create("Bee", kerberos.InitialKey([]byte("bee"))); err == nil {
		t.Fatal("wrote an account file over the load limit")
	}
	if _, ok := store.Lookup("Bee"); ok {
		t.Fatal("refused account kept in memory")
	}
	if _, err := Open(path); err != nil {
		t.Fatalf("file no longer loads: %v", err)
	}
}

// Contacts are stored as text: invalid UTF-8 becomes U+FFFD before the
// 255-byte limit is checked, so memory, the stored copy and the next load
// agree, and a contact that grows past the limit is refused.
func TestContactsAreCheckedAsStored(t *testing.T) {
	path := filepath.Join(t.TempDir(), "accounts.json")
	store, err := Open(path)
	if err != nil {
		t.Fatal(err)
	}
	ace, err := store.Create("Ace", kerberos.InitialKey([]byte("ace")))
	if err != nil {
		t.Fatal(err)
	}
	grows := strings.Repeat("\xe9a", 100) // 200 bytes, 400 once converted
	if err := store.UpdateContact(ace.PID, grows); err == nil {
		t.Fatal("accepted a contact that is too long once stored")
	}
	if err := store.UpdateContact(ace.PID, "\xe9@example.test"); err != nil {
		t.Fatal(err)
	}
	if got, _ := store.LookupPID(ace.PID); got.Contact != "\uFFFD@example.test" {
		t.Fatalf("contact in memory %q", got.Contact)
	}
	if _, err := Open(path); err != nil {
		t.Fatalf("store no longer loads: %v", err)
	}
}

// Each invalid byte becomes its own U+FFFD, as encoding/json writes it, and
// the 255-byte limit applies to that stored form at signup and on update.
func TestContactConversionMatchesTheJSONFile(t *testing.T) {
	if got := StoredText("\xff\xfe@x"); got != "\uFFFD\uFFFD@x" {
		t.Fatalf("converted %q", got)
	}
	encoded, err := json.Marshal("\xff\xfe@x")
	if err != nil {
		t.Fatal(err)
	}
	var decoded string
	if err := json.Unmarshal(encoded, &decoded); err != nil || decoded != StoredText("\xff\xfe@x") {
		t.Fatalf("JSON keeps %q", decoded)
	}
	store, err := Open(filepath.Join(t.TempDir(), "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	// One invalid byte stores as three: 84 of them fill 252 bytes.
	fits := strings.Repeat("\xe9", 84) + "abc"     // 255 bytes stored
	tooLong := strings.Repeat("\xe9", 84) + "abcd" // 256 bytes stored
	if _, err := store.CreateWithContact("Ace", kerberos.InitialKey([]byte("a")), fits); err != nil {
		t.Fatalf("signup at the limit: %v", err)
	}
	if _, err := store.CreateWithContact("Bee", kerberos.InitialKey([]byte("b")), tooLong); err == nil {
		t.Fatal("signup over the limit accepted")
	}
	ace, _ := store.Lookup("Ace")
	if len(ace.Contact) != 255 {
		t.Fatalf("stored contact is %d bytes", len(ace.Contact))
	}
	if err := store.UpdateContact(ace.PID, tooLong); err == nil {
		t.Fatal("update over the limit accepted")
	}
	if err := store.UpdateContact(ace.PID, fits); err != nil {
		t.Fatalf("update at the limit: %v", err)
	}
}
