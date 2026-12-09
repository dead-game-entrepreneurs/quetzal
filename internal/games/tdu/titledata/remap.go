package titledata

import (
	"fmt"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

// Remap re-keys a pre-global title-data file (src) to the shared account
// PIDs and names and writes it to dst. A missing src writes nothing.
func Remap(src, dst storage.Doc, m accounts.Remap) error {
	if _, found, err := src.Read(maxStateBytes); err != nil || !found {
		return err
	}
	old, err := Open(src)
	if err != nil {
		return fmt.Errorf("TDU title data: %w", err)
	}
	d := old.data
	next := diskState{Version: d.Version, NextFile: d.NextFile, Games: make(map[uint32]GameStats, len(d.Games)),
		Events: make(map[string]EventStats, len(d.Events)), Files: make(map[uint32]File, len(d.Files))}
	for pid, stats := range d.Games {
		shared, err := m.PID(pid)
		if err != nil {
			return fmt.Errorf("TDU title data: %w", err)
		}
		// Stats carry the player's name, which name lookups and the
		// game's own leaderboard display match.
		stats.Name = m.Name(stats.Name)
		next.Games[shared] = stats
	}
	for key, event := range d.Events {
		var pid uint32
		var id uint64
		if _, err := fmt.Sscanf(key, "%d:%d", &pid, &id); err != nil {
			return fmt.Errorf("TDU title data: event key %q", key)
		}
		shared, err := m.PID(pid)
		if err != nil {
			return fmt.Errorf("TDU title data: %w", err)
		}
		event.Name = m.Name(event.Name)
		next.Events[eventKey(shared, id)] = event
	}
	for id, file := range d.Files {
		shared, err := m.PID(file.Owner)
		if err != nil {
			return fmt.Errorf("TDU title data: %w", err)
		}
		file.Owner = shared
		file.Stats.Creator = m.Name(file.Stats.Creator)
		next.Files[id] = file
	}
	return (&Store{doc: dst}).persist(next)
}
