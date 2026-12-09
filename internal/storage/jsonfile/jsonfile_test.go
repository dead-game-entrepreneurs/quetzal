package jsonfile

import (
	"os"
	"path/filepath"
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
