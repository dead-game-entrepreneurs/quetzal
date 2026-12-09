// Package jsonfile replaces private state files atomically. Every Quetzal
// store (accounts, rankings, community, friends, clans, statistics, title
// data) commits its next state here before publishing it in memory.
package jsonfile

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
)

// Replace writes data to a synced 0600 temporary file in path's directory,
// renames it over path and syncs the directory. It either installs the new
// file or returns an error with the previous file back in place, so a store
// that publishes its next state in memory only after Replace succeeds always
// matches what it will load: a refused password change keeps the old
// password and tickets, a refused clan demotion keeps the officer, both on
// disk and in memory. A directory that cannot be synced counts as refused,
// since the rename might not survive a crash. Only if restoring the previous
// file also fails can disk and memory differ (the error says so).
func Replace(path string, data []byte) error {
	dir := filepath.Dir(path)
	f, err := os.CreateTemp(dir, "."+filepath.Base(path)+"-*")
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
	// A hard link keeps the previous file for restoring.
	previous := f.Name() + ".previous"
	hadPrevious := true
	if err := os.Link(path, previous); errors.Is(err, os.ErrNotExist) {
		hadPrevious = false
	} else if err != nil {
		return err
	} else {
		defer os.Remove(previous)
	}
	if err := os.Rename(f.Name(), path); err != nil {
		return err
	}
	syncErr := syncDir(dir)
	if syncErr == nil {
		return nil
	}
	var restoreErr error
	if hadPrevious {
		restoreErr = os.Rename(previous, path)
	} else {
		restoreErr = os.Remove(path)
	}
	if restoreErr != nil {
		return fmt.Errorf("sync %s: %w; restoring the previous file also failed, so it may not match memory: %v", dir, syncErr, restoreErr)
	}
	_ = syncDir(dir)
	return fmt.Errorf("sync %s: %w (previous file restored)", dir, syncErr)
}

// syncDir makes a rename in dir durable. Tests replace it.
var syncDir = func(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	err = d.Sync()
	if closeErr := d.Close(); err == nil {
		err = closeErr
	}
	return err
}

// ErrUnsafe rejects a state file that is not a private (0600-style) regular
// file within the size limit.
var ErrUnsafe = errors.New("state file must be a private regular file within its size limit")

// ErrTrailing rejects data after the JSON value.
var ErrTrailing = errors.New("trailing data after state")

// Load strictly decodes path into v: the file must be a regular file with no
// group or other permissions and at most limit bytes; unknown fields and
// trailing data are rejected. A missing file reports found == false.
func Load(path string, limit int64, v any) (found bool, err error) {
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > limit {
		return true, ErrUnsafe
	}
	f, err := os.Open(path)
	if err != nil {
		return true, err
	}
	defer f.Close()
	d := json.NewDecoder(io.LimitReader(f, limit+1))
	d.DisallowUnknownFields()
	if err := d.Decode(v); err != nil {
		return true, err
	}
	var extra any
	if d.Decode(&extra) != io.EOF {
		return true, ErrTrailing
	}
	return true, nil
}
