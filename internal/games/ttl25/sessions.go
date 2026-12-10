package ttl25

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/binary"
	"errors"
	"log/slog"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"

	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
)

type sessionOwner struct {
	port uint16
	peer uint64
	pid  uint32
}

func ownerOf(peer prudp.Peer, pid uint32) sessionOwner {
	return sessionOwner{peer.LocalPort, peer.ID, pid}
}

type sessionRecord struct {
	owner   sessionOwner
	data    ddl.AnyData
	fields  map[string]string
	input   []byte
	members map[sessionOwner]string
	// Round reporting outlives native participation. Keep exact connections
	// authorized until disconnect/expiry, and retain departed players as targets.
	reporters  map[sessionOwner]bool
	reportPIDs map[uint32]bool
	url        string
	state      uint32
	// A departed host's gathering remains available only to its existing
	// participants until the native elected host claims it with 21/27.
	migrationUntil time.Time
	departedHost   sessionOwner
	// playingSince is when a round entered its active state (stats.go).
	playingSince time.Time
}
type sessionRegistry struct {
	mu       sync.Mutex
	next     uint32
	rooms    map[uint32]sessionRecord
	runtime  string
	name     func(uint32) string
	invites  map[uint32]map[uint32]string
	urls     map[sessionOwner]string
	peers    map[sessionOwner]prudp.Peer
	finished map[uint32]finishedRound
	now      func() time.Time
	relay    *nativeRelay
	log      *slog.Logger
}

type finishedRound struct {
	room    sessionRecord
	expires time.Time
}

func newSessions() *sessionRegistry {
	return &sessionRegistry{next: 10000, rooms: make(map[uint32]sessionRecord), runtime: rand.Text(), name: func(uint32) string { return "" }, invites: map[uint32]map[uint32]string{}, urls: map[sessionOwner]string{}, peers: map[sessionOwner]prudp.Peer{}, finished: map[uint32]finishedRound{}, now: time.Now}
}

var sessionNumbers = []string{"levelIndex", "gameType", "timeLimit", "scoreLimit", "tagLimit", "bestOfSeries", "maxPlayers", "reservedPlayers", "totalConnectedPlayers"}
var sessionBools = []string{"isCustomQuery", "isRanked", "isPrivate", "playersRespawn", "friendlyFire", "apprehension", "arcadeDamage", "selfDamage", "alternatingTeams"}

func readNewSession(args []byte) (ddl.AnyData, map[string]string, error) {
	r := ddl.NewReader(args)
	data := ddl.AnyData{Type: r.String(255)}
	n := r.U32()
	if (data.Type != "TTLSession" && data.Type != "TTLRound") || n > 2048 {
		return data, nil, ddl.ErrMalformed
	}
	data.Payload = bytes.Clone(r.Raw(int(n)))
	if !r.Done() {
		return data, nil, ddl.ErrMalformed
	}
	r = ddl.NewReader(data.Payload)
	body := r.U32()
	baseReader := ddl.NewReader(r.Rest())
	base := baseReader.Gathering()
	r.Raw(r.Remaining() - baseReader.Remaining())
	if baseReader.Err() != nil || len(base.Description) > 255 {
		r.Fail()
	}
	id, owner, host := base.ID, base.OwnerPID, base.HostPID
	min, max := uint32(base.MinParticipants), uint32(base.MaxParticipants)
	description := base.Description
	fields := map[string]string{}
	if data.Type == "TTLSession" {
		fields["levelName"] = r.String(255)
		for _, name := range sessionNumbers {
			fields[name] = strconv.FormatUint(uint64(r.U32()), 10)
		}
		for _, name := range sessionBools {
			b := r.Raw(1)
			if b == nil || b[0] > 1 {
				return data, nil, ddl.ErrMalformed
			}
			fields[name] = strconv.Itoa(int(b[0]))
		}
	} else {
		fields["isPrivate"] = "0"
		if r.Bool() {
			fields["isPrivate"] = "1"
		}
		for _, name := range []string{"levelIndex", "gameType", "timeLimit"} {
			fields[name] = strconv.FormatUint(uint64(r.U32()), 10)
		}
		fields["levelName"] = r.String(255)
		fields["ranking"] = strconv.FormatUint(uint64(r.U32()), 10)
		capacity := max
		if capacity == 0 {
			capacity = 32
		}
		fields["maxPlayers"] = strconv.FormatUint(uint64(capacity), 10)
		fields["reservedPlayers"] = "0"
		fields["totalConnectedPlayers"] = "0"
	}
	if !r.Done() || uint64(body) != uint64(len(data.Payload)-4) || id != 0 || owner != 0 || host != 0 || min > max || max > 32 {
		return data, nil, ddl.ErrMalformed
	}
	if data.Type == "TTLSession" && (max == 0 || !acceptsText(description) || fields["levelName"] == "") {
		return data, nil, ddl.ErrMalformed
	}
	players, _ := strconv.ParseUint(fields["maxPlayers"], 10, 32)
	reserved, _ := strconv.ParseUint(fields["reservedPlayers"], 10, 32)
	connected, _ := strconv.ParseUint(fields["totalConnectedPlayers"], 10, 32)
	if players == 0 || players > 32 || reserved > players || connected > players {
		return data, nil, ddl.ErrMalformed
	}
	return data, fields, nil
}

func (s *sessionRegistry) register(peer prudp.Peer, pid uint32, args []byte) ([]byte, error) {
	data, fields, err := readNewSession(args)
	if err != nil {
		return nil, err
	}
	if pid < 1000 {
		return nil, errors.New("session requires named principal")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneMigrations()
	owner := ownerOf(peer, pid)
	for id, room := range s.rooms {
		if room.migrationUntil.IsZero() && room.owner == owner && room.data.Type == data.Type {
			if bytes.Equal(room.input, args) {
				s.roomEvent("matchmaking room registration reused", owner, id, room)
				return ddl.AppendU32(nil, id), nil
			}
			return nil, errors.New("connection already hosts a session")
		}
	}
	if len(s.rooms) >= 1024 {
		return nil, errors.New("session capacity reached")
	}
	id := s.next
	s.next++
	binary.LittleEndian.PutUint32(data.Payload[4:], id)
	binary.LittleEndian.PutUint32(data.Payload[8:], pid)
	binary.LittleEndian.PutUint32(data.Payload[12:], pid)
	room := sessionRecord{owner: owner, data: data, fields: fields, input: bytes.Clone(args), members: map[sessionOwner]string{}}
	if data.Type == "TTLRound" {
		room.reporters = map[sessionOwner]bool{owner: true}
		room.reportPIDs = map[uint32]bool{pid: true}
	}
	s.rooms[id] = room
	s.roomEvent("matchmaking room registered", owner, id, s.rooms[id])
	return ddl.AppendU32(nil, id), nil
}

func (s *sessionRegistry) unregister(peer prudp.Peer, pid uint32, args []byte) ([]byte, error) {
	r := ddl.NewReader(args)
	id := r.U32()
	if !r.Done() {
		return nil, ddl.ErrMalformed
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	room, ok := s.rooms[id]
	if !ok || room.owner != ownerOf(peer, pid) {
		return []byte{0}, nil
	}
	s.finishRound(id, room)
	s.removeRoom(id, room, "unregistered")
	return []byte{1}, nil
}
func (s *sessionRegistry) disconnect(peer prudp.Peer, pid uint32) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.disconnectLocked(ownerOf(peer, pid))
}

func (s *sessionRegistry) disconnectLocked(owner sessionOwner) {
	delete(s.urls, owner)
	delete(s.peers, owner)
	s.relay.removeParticipant(owner, 0)
	for id, round := range s.finished {
		delete(round.room.reporters, owner)
		delete(round.room.members, owner)
		s.finished[id] = round
	}
	for id, room := range s.rooms {
		delete(room.reporters, owner)
		s.leaveRoom(owner, id, room, "connection closed")
	}
	s.pruneMigrations()
}

// The retail query builder emits equality predicates joined by AND. This
// evaluates typed room fields directly; no incoming text is executed as SQL.
func parseSessionQuery(query string) (map[string]string, error) {
	const prefix = "WHERE "
	if !strings.HasPrefix(query, prefix) {
		return nil, service.Unsupported("unsupported session query")
	}
	filters := make(map[string]string)
	hasType := false
	for _, term := range strings.Split(strings.TrimPrefix(query, prefix), " AND ") {
		parts := strings.SplitN(term, " = ", 2)
		if len(parts) != 2 {
			return nil, ddl.ErrMalformed
		}
		if parts[0] == "Gatherings.type" {
			if hasType || parts[1] != "'TTLSession'" {
				return nil, ddl.ErrMalformed
			}
			hasType = true
			continue
		}
		if !strings.HasPrefix(parts[0], "TTLSessions.") {
			return nil, ddl.ErrMalformed
		}
		name := strings.TrimPrefix(parts[0], "TTLSessions.")
		value := parts[1]
		if _, duplicate := filters[name]; duplicate {
			return nil, ddl.ErrMalformed
		}
		if name == "levelName" {
			if len(value) < 2 || value[0] != '\'' || value[len(value)-1] != '\'' || strings.Contains(value[1:len(value)-1], "'") {
				return nil, ddl.ErrMalformed
			}
			filters[name] = value[1 : len(value)-1]
			continue
		}
		known := false
		isBool := false
		for _, field := range sessionNumbers {
			known = known || name == field
		}
		for _, field := range sessionBools {
			if name == field {
				known = true
				isBool = true
			}
		}
		n, err := strconv.ParseUint(value, 10, 32)
		if !known || err != nil || isBool && n > 1 {
			return nil, ddl.ErrMalformed
		}
		filters[name] = strconv.FormatUint(n, 10)
	}
	if !hasType {
		return nil, ddl.ErrMalformed
	}
	return filters, nil
}

func (s *sessionRegistry) search(args []byte) ([]byte, error) {
	return s.searchFor(prudp.Peer{}, 0, rmc.Request{Protocol: 101, Method: 2, Args: args})
}

func (s *sessionRegistry) searchFor(peer prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
	r := ddl.NewReader(request.Args)
	query := r.String(4096)
	offset, count := r.U32(), r.U32()
	log := s.searchLogger(peer, pid, request, query, offset, count)
	if !r.Done() || count > 100 {
		log.Warn("matchmaking search rejected", "reason", "invalid request envelope or result limit")
		return nil, ddl.ErrMalformed
	}
	filters, err := parseSessionQuery(query)
	if err != nil {
		log.Warn("matchmaking search rejected", "reason", err.Error())
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	s.pruneMigrations()
	ids := make([]uint32, 0, len(s.rooms))
	all := make([]uint32, 0, len(s.rooms))
	for id := range s.rooms {
		all = append(all, id)
	}
	sort.Slice(all, func(i, j int) bool { return all[i] < all[j] })
	total, details := 0, 0
	excluded := map[string]int{}
	for _, id := range all {
		room := s.rooms[id]
		if room.data.Type != "TTLSession" || !room.migrationUntil.IsZero() {
			continue
		}
		total++
		mismatched := []string{}
		for field, value := range filters {
			if room.fields[field] != value {
				mismatched = append(mismatched, field)
				excluded[field]++
			}
		}
		if len(mismatched) == 0 {
			ids = append(ids, id)
		}
		if details < 32 && log.Enabled(context.Background(), slog.LevelDebug) {
			sort.Strings(mismatched)
			log.Debug("matchmaking browse candidate", "room", id, "room_state", s.roomDiagnostic(id, room), "mismatched_fields", mismatched)
			details++
		}
	}
	sort.Slice(ids, func(i, j int) bool { return ids[i] < ids[j] })
	start := min(uint64(offset), uint64(len(ids)))
	end := min(start+uint64(count), uint64(len(ids)))
	log.Info("matchmaking search completed", "filters", diagnosticFilters(filters), "total_rooms", total,
		"matched_count", len(ids), "returned_room_ids", ids[start:end], "excluded_by_filter", excluded,
		"candidate_details_logged", details)
	b := ddl.AppendU32(nil, uint32(end-start))
	for _, id := range ids[start:end] {
		b = ddl.AppendAny(b, s.rooms[id].data)
	}
	return b, nil
}
