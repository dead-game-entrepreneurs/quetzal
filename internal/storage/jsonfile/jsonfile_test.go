package jsonfile

import (
	"errors"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestReplaceWritesPrivateFileAtomically(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	for _, body := range []string{"{\"v\":1}\n", "{\"v\":2}\n"} {
		if err := Replace(path, []byte(body)); err != nil {
			t.Fatal(err)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != body {
			t.Fatalf("contents %q %v", got, err)
		}
		info, _ := os.Stat(path)
		if info.Mode().Perm() != 0o600 {
			t.Fatalf("mode %v", info.Mode())
		}
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("temporary files left behind: %v", entries)
	}
}

func TestReplaceFailureKeepsOldFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "missing", "state.json")
	if err := Replace(path, []byte("x")); err == nil {
		t.Fatal("write into a missing directory succeeded")
	}
}

// A directory that cannot be synced refuses the write and puts the previous
// file (or no file) back, so callers keep their old state in memory.
func TestReplaceRestoresPreviousFileWhenDirectorySyncFails(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := Replace(path, []byte("old")); err != nil {
		t.Fatal(err)
	}
	fresh := filepath.Join(filepath.Dir(path), "fresh.json")
	saved := syncDir
	t.Cleanup(func() { syncDir = saved })
	failed := errors.New("synthetic sync failure")
	// Each write's first sync fails; the restore's sync succeeds.
	calls := 0
	syncDir = func(string) error {
		calls++
		if calls%2 == 1 {
			return failed
		}
		return nil
	}
	if err := Replace(path, []byte("new")); !errors.Is(err, failed) || !strings.Contains(err.Error(), "(previous file restored)") {
		t.Fatalf("error %v", err)
	}
	if err := Replace(fresh, []byte("new")); !errors.Is(err, failed) {
		t.Fatalf("error %v", err)
	}
	syncDir = saved
	if got, err := os.ReadFile(path); err != nil || string(got) != "old" {
		t.Fatalf("contents %q %v", got, err)
	}
	if _, err := os.Lstat(fresh); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("refused first write left a file: %v", err)
	}
	entries, _ := os.ReadDir(filepath.Dir(path))
	if len(entries) != 1 {
		t.Fatalf("files left behind: %v", entries)
	}
}

// When restoring cannot be synced either, the error says so instead of
// claiming the previous file is back.
func TestReplaceReportsAnUnsyncedRestore(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := Replace(path, []byte("old")); err != nil {
		t.Fatal(err)
	}
	saved := syncDir
	t.Cleanup(func() { syncDir = saved })
	syncDir = func(string) error { return errors.New("synthetic sync failure") }
	err := Replace(path, []byte("new"))
	if err == nil || strings.Contains(err.Error(), "(previous file restored)") || !strings.Contains(err.Error(), "not synced") {
		t.Fatalf("error %v", err)
	}
	if got, _ := os.ReadFile(path); string(got) != "old" {
		t.Fatalf("contents %q", got)
	}
}

// Restore points an interrupted or failed write left behind hold superseded
// private data; the next durable write removes them.
func TestReplaceRemovesLeftoverRestorePoints(t *testing.T) {
	path := filepath.Join(t.TempDir(), "state.json")
	if err := Replace(path, []byte("old")); err != nil {
		t.Fatal(err)
	}
	stale := filepath.Join(filepath.Dir(path), ".state.json-123.previous")
	if err := os.Link(path, stale); err != nil {
		t.Fatal(err)
	}
	other := filepath.Join(filepath.Dir(path), ".other.json-123.previous")
	if err := os.WriteFile(other, []byte("x"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := Replace(path, []byte("new")); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Lstat(stale); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("restore point kept: %v", err)
	}
	if _, err := os.Lstat(other); err != nil {
		t.Fatal("another file's restore point was removed")
	}
}

func TestLoadIsStrict(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "state.json")
	var v struct{ A int }
	if found, err := Load(path, 64, &v); found || err != nil {
		t.Fatalf("missing file: %v %v", found, err)
	}
	for _, test := range []struct {
		body string
		mode os.FileMode
		want error
	}{
		{`{"A":1}`, 0o600, nil},
		{`{"A":1}`, 0o640, ErrUnsafe},
		{`{"A":1}{}`, 0o600, ErrTrailing},
		{`{"A":1,"B":2}`, 0o600, errors.New("unknown field")},
		{`{"A":1}` + strings.Repeat(" ", 64), 0o600, ErrUnsafe},
	} {
		if err := os.WriteFile(path, []byte(test.body), test.mode); err != nil {
			t.Fatal(err)
		}
		_ = os.Chmod(path, test.mode)
		found, err := Load(path, 64, &v)
		switch {
		case !found:
			t.Fatalf("%q: not found", test.body)
		case test.want == nil && (err != nil || v.A != 1):
			t.Fatalf("%q: %v %v", test.body, v, err)
		case test.want != nil && err == nil:
			t.Fatalf("%q accepted", test.body)
		case test.want == ErrUnsafe || test.want == ErrTrailing:
			if !errors.Is(err, test.want) {
				t.Fatalf("%q: %v", test.body, err)
			}
		}
	}
}
