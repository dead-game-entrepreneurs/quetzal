// Package storage is where a tenant keeps its persistent state: named
// documents (each title's validated JSON state, such as 25 to Life's
// community or Snowblind's clans), private keys and its exclusive lock.
//
// PostgreSQL (internal/storage/postgres) is the production store; the shared
// account directory lives there in its own tables (internal/storage/accounts
// defines the Backend it implements). Dir keeps the same state in a
// directory of private files, for tests, standalone runs and as the source
// of a one-time import into PostgreSQL.
package storage

import (
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/state"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/jsonfile"
)

// Doc is one named state document. Writes replace it atomically.
type Doc interface {
	// Read returns the stored bytes; a missing document reports found false.
	// Documents larger than limit are refused (ErrUnsafe).
	Read(limit int64) (data []byte, found bool, err error)
	Replace(data []byte) error
}

// Tenant is one title's storage.
type Tenant interface {
	// Doc names a document, such as "clans" or "title-data".
	Doc(name string) Doc
	// Key returns a private 16-byte key, generating and storing it on first
	// use. Replacing a principal key invalidates every issued ticket.
	Key(name string) (kerberos.Key, error)
	// Lock takes the tenant's exclusive lock: only one process may write it.
	Lock() (release func(), err error)
}

// ErrUnsafe rejects a document that is too large or, for files, not a
// private regular file.
var ErrUnsafe = jsonfile.ErrUnsafe

// ErrTrailing rejects data after a document's JSON value.
var ErrTrailing = jsonfile.ErrTrailing

// Load strictly decodes a document: unknown fields and trailing data are
// rejected. A missing document reports found false.
func Load(doc Doc, limit int64, v any) (found bool, err error) {
	data, found, err := doc.Read(limit)
	if err != nil || !found {
		return found, err
	}
	d := json.NewDecoder(strings.NewReader(string(data)))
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

// Dir keeps a tenant in a directory: document "x" is the private file x.json,
// key "x" is x.key and the lock is .lock.
type Dir string

func (d Dir) Doc(name string) Doc { return File(filepath.Join(string(d), name+".json")) }

func (d Dir) Key(name string) (kerberos.Key, error) { return state.LoadKey(string(d), name+".key") }

func (d Dir) Lock() (func(), error) {
	lock, err := state.Lock(string(d))
	if err != nil {
		return nil, err
	}
	return func() { _ = lock.Close() }, nil
}

// File is a document stored as one private file at path. Its directory
// must exist (Dir.Lock and Dir.Key create it).
func File(path string) Doc { return FilePath(path) }

// FilePath is the file document type; tests convert back to a path with it.
type FilePath string

func (f FilePath) Read(limit int64) ([]byte, bool, error) {
	info, err := os.Lstat(string(f))
	if errors.Is(err, os.ErrNotExist) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if !info.Mode().IsRegular() || info.Mode().Perm()&0o077 != 0 || info.Size() > limit {
		return nil, true, ErrUnsafe
	}
	data, err := os.ReadFile(string(f))
	if err != nil {
		return nil, true, err
	}
	if int64(len(data)) > limit {
		return nil, true, ErrUnsafe
	}
	return data, true, nil
}

func (f FilePath) Replace(data []byte) error {
	return jsonfile.Replace(string(f), data)
}
