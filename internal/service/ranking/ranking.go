// Package ranking keeps a title's persistent bootstrap Ranking gathering: the
// one shared metadata record that clients look up with MatchMaking 21/18
// (FindByDescription) and create through 21/1 when it is absent. 25 to Life
// (Nonladder) and Project: Snowblind (BO3Stats) use it.
package ranking

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"sync"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/jsonfile"
)

// Spec identifies title-owned bootstrap metadata. Empty column lists are
// supported; concrete column codecs must be added before accepting other lists.
type Spec struct{ Description, Name string }

// Store holds one title-specific shared Ranking gathering,
// creating it when absent. This is metadata, not a playable game session.
type Store struct {
	mu     sync.Mutex
	path   string
	spec   Spec
	record *ddl.AnyData
}

type rankingDisk struct {
	Version int         `json:"version"`
	Record  ddl.AnyData `json:"record"`
}

func Open(path string, spec Spec) (*Store, error) {
	if spec.Description == "" || spec.Name == "" {
		return nil, errors.New("ranking metadata is required")
	}
	s := &Store{path: path, spec: spec}
	var disk rankingDisk
	found, err := jsonfile.Load(path, 4096, &disk)
	switch {
	case errors.Is(err, jsonfile.ErrUnsafe):
		return nil, errors.New("invalid ranking state file")
	case errors.Is(err, jsonfile.ErrTrailing):
		return nil, errors.New("invalid ranking state")
	case err != nil:
		return nil, err
	case !found:
		return s, nil
	}
	if disk.Version != 1 || Validate(disk.Record, false, spec) != nil {
		return nil, errors.New("invalid ranking state")
	}
	s.record = &disk.Record
	return s, nil
}

func Validate(data ddl.AnyData, creating bool, spec Spec) error {
	if data.Type != "Ranking" || len(data.Payload) > 1024 {
		return ddl.ErrMalformed
	}
	r := ddl.NewReader(data.Payload)
	n := r.U32()
	id, owner, host := r.U32(), r.U32(), r.U32()
	limits := r.U32() // min/max participants are two packed u16 values.
	policy, argument, flags, state := r.U32(), r.U32(), r.U32(), r.U32()
	description, name := r.String(255), r.String(255)
	children := r.U32()
	if !r.Done() || uint64(n) != uint64(len(data.Payload)-4) || host != 0 || limits != 0 || policy != 2 || argument != 0x20 || flags != 1 || state != 0 || description != spec.Description || name != spec.Name || children != 0 {
		return ddl.ErrMalformed
	}
	if creating && (id != 0 || owner != 0) || !creating && (id != 1 || owner < 1000) {
		return ddl.ErrMalformed
	}
	return nil
}

func (s *Store) Handle(pid uint32, request rmc.Request) ([]byte, error) {
	if request.Protocol == 21 && request.Method == 24 {
		r := ddl.NewReader(request.Args)
		r.U32() // result offset
		count := r.U32()
		if !r.Done() || count > 100 {
			return nil, ddl.ErrMalformed
		}
		// FindInvitations: no gathering invitations have been created.
		return binary.LittleEndian.AppendUint32(nil, 0), nil
	}
	if request.Protocol != 21 || (request.Method != 1 && request.Method != 18) {
		return nil, service.Unsupported("unsupported protocol or method")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	r := ddl.NewReader(request.Args)
	if request.Method == 18 {
		description := r.String(255)
		offset, count := r.U32(), r.U32()
		if !r.Done() || count > 100 {
			return nil, ddl.ErrMalformed
		}
		// Reply is a count followed by ddl.AnyData records; no qResult prefix.
		if description != s.spec.Description || offset != 0 || count == 0 || s.record == nil {
			return binary.LittleEndian.AppendUint32(nil, 0), nil
		}
		var w ddl.Writer
		w.U32(1)
		w.Any(*s.record)
		return w.Bytes()
	}
	data := ddl.AnyData{Type: r.String(255)}
	n := r.U32()
	if n > 1024 {
		return nil, ddl.ErrMalformed
	}
	data.Payload = bytes.Clone(r.Raw(int(n)))
	if !r.Done() || Validate(data, true, s.spec) != nil || pid < 1000 {
		return nil, ddl.ErrMalformed
	}
	// Two clients can both observe an empty lookup. Keep one shared record.
	if s.record == nil {
		binary.LittleEndian.PutUint32(data.Payload[4:], 1)
		binary.LittleEndian.PutUint32(data.Payload[8:], pid)
		if err := s.save(data); err != nil {
			return nil, err
		}
		s.record = &data
	}
	// RegisterGathering returns only the assigned gathering ID.
	return binary.LittleEndian.AppendUint32(nil, 1), nil
}

func (s *Store) save(data ddl.AnyData) error {
	b, err := json.MarshalIndent(rankingDisk{Version: 1, Record: data}, "", "  ")
	if err != nil {
		return err
	}
	return jsonfile.Replace(s.path, append(b, '\n'))
}

// Contains reports whether bootstrap registration has assigned this ID.
func (s *Store) Contains(id uint32) bool {
	s.mu.Lock()
	defer s.mu.Unlock()
	return id == 1 && s.record != nil
}

// Remap re-keys a pre-global ranking file (src): the record's creator PID
// (payload bytes 8..11) becomes the shared PID. A missing src writes nothing.
func Remap(src, dst string, spec Spec, m accounts.Remap) error {
	if _, err := os.Lstat(src); errors.Is(err, os.ErrNotExist) {
		return nil
	}
	old, err := Open(src, spec)
	if err != nil {
		return err
	}
	if old.record == nil {
		return nil
	}
	record := ddl.AnyData{Type: old.record.Type, Payload: bytes.Clone(old.record.Payload)}
	if creator := binary.LittleEndian.Uint32(record.Payload[8:]); creator != 0 {
		shared, err := m.PID(creator)
		if err != nil {
			return fmt.Errorf("ranking: %w", err)
		}
		binary.LittleEndian.PutUint32(record.Payload[8:], shared)
	}
	return (&Store{path: dst, spec: spec}).save(record)
}
