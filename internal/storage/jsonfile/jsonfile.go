// Package jsonfile replaces private state files atomically. Every Quetzal
// store (accounts, rankings, community, friends, clans, statistics, title
// data) commits its next state here before publishing it in memory.
package jsonfile

import (
	"os"
	"path/filepath"
)

// Replace writes data to a synced 0600 temporary file in path's directory,
// renames it over path and then syncs the directory (best effort: the file
// is already committed once the rename succeeds).
func Replace(path string, data []byte) error {
	f, err := os.CreateTemp(filepath.Dir(path), "."+filepath.Base(path)+"-*")
	if err != nil {
		return err
	}
	defer os.Remove(f.Name())
	defer f.Close()
	if err := f.Chmod(0o600); err != nil {
		return err
	}
	if _, err := f.Write(data); err != nil {
		return err
	}
	if err := f.Sync(); err != nil {
		return err
	}
	if err := f.Close(); err != nil {
		return err
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	if dir, err := os.Open(filepath.Dir(path)); err == nil {
		_ = dir.Sync()
		_ = dir.Close()
	}
	return nil
}
