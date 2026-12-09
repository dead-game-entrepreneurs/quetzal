// Package jsonfile replaces private state files atomically. Every Quetzal
// store (accounts, rankings, community, friends, clans, statistics, title
// data) commits its next state here before publishing it in memory.
package jsonfile

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
)

// Replace writes data to a synced 0600 temporary file in path's directory,
// renames it over path and then syncs the directory. A directory sync
// failure is returned: the new file is in place but might not survive a
// crash, so callers must not report the change as saved (a clan demotion
// that rolls back on restart would hand an officer's rights back).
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
	dir, err := os.Open(filepath.Dir(path))
	if err != nil {
		return err
	}
	err = dir.Sync()
	if closeErr := dir.Close(); err == nil {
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
