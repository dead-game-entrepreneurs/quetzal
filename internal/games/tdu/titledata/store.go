package titledata

import (
	"errors"
	"fmt"
	"strings"
	"sync"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

const (
	maxRecords    = 16384
	maxGames      = 4096
	maxFiles      = 128
	maxStateBytes = 24 << 20
)

type File struct {
	Stats FileStats
	Owner uint32
	Data  []byte
}

// diskState is the live snapshot and the legacy version-1 decoding shape.
// Current persistence uses the explicit, byte-preserving stateV2 DTO.
type diskState struct {
	Version  int
	NextFile uint32
	Games    map[uint32]GameStats
	Events   map[string]EventStats
	Files    map[uint32]File
}
type Store struct {
	mu   sync.Mutex
	doc  storage.Doc
	data diskState
}

func eventKey(pid uint32, id uint64) string { return fmt.Sprintf("%d:%d", pid, id) }
func Open(doc storage.Doc) (*Store, error) {
	if doc == nil {
		return nil, errors.New("title data document required")
	}
	s := &Store{doc: doc, data: diskState{Version: diskVersion, NextFile: 1, Games: map[uint32]GameStats{}, Events: map[string]EventStats{}, Files: map[uint32]File{}}}
	b, found, err := doc.Read(maxStateBytes)
	if errors.Is(err, storage.ErrUnsafe) {
		return nil, errors.New("title data must be a bounded private regular file")
	}
	if err != nil {
		return nil, err
	}
	if !found {
		if err = s.persist(s.data); err != nil {
			return nil, err
		}
		return s, nil
	}
	s.data, err = decodeState(b)
	if err != nil {
		return nil, err
	}
	if s.data.Version != diskVersion || s.data.NextFile == 0 || s.data.Games == nil || s.data.Events == nil || s.data.Files == nil || len(s.data.Games) > maxGames || len(s.data.Events) > maxRecords || len(s.data.Files) > maxFiles {
		return nil, errors.New("invalid title data state")
	}
	for pid, g := range s.data.Games {
		if pid == 0 || !validstr(g.Name, 15) || g.Name == "" {
			return nil, ErrWire
		}
	}
	for key, e := range s.data.Events {
		parts := strings.Split(key, ":")
		var pid uint32
		var id uint64
		if len(parts) != 2 {
			return nil, ErrWire
		}
		if _, err := fmt.Sscanf(key, "%d:%d", &pid, &id); err != nil || pid == 0 || id != e.EventID || key != eventKey(pid, id) || !validstr(e.Name, 15) || e.Name == "" {
			return nil, ErrWire
		}
	}
	for id, f := range s.data.Files {
		if id == 0 || id >= s.data.NextFile || f.Stats.ID != uint64(id) || f.Owner == 0 || len(f.Data) == 0 || len(f.Data) > MaxBlob || !validstr(f.Stats.Name, 255) || !validstr(f.Stats.Description, 255) || !validstr(f.Stats.Creator, 15) {
			return nil, ErrWire
		}
	}
	return s, nil
}
func (s *Store) persist(d diskState) error {
	b, err := encodeState(d)
	if err != nil {
		return err
	}
	if len(b)+1 > maxStateBytes {
		return errors.New("title data capacity reached")
	}
	return s.doc.Replace(append(b, '\n'))
}

// Transactions commit the private file before replacing the live snapshot.
func (s *Store) mutate(fn func(*diskState) error) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	next := s.data
	next.Games = make(map[uint32]GameStats, len(s.data.Games))
	for k, v := range s.data.Games {
		next.Games[k] = v
	}
	next.Events = make(map[string]EventStats, len(s.data.Events))
	for k, v := range s.data.Events {
		next.Events[k] = v
	}
	next.Files = make(map[uint32]File, len(s.data.Files))
	for k, v := range s.data.Files {
		next.Files[k] = v
	}
	if err := fn(&next); err != nil {
		return err
	}
	if err := s.persist(next); err != nil {
		return err
	}
	s.data = next
	return nil
}
