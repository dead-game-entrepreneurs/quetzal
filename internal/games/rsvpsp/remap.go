package rsvpsp

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strconv"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

// Remap re-keys Rainbow Six Vegas's pre-global state files in backup to the
// shared account PIDs and writes them to dir: friendships, friend requests
// and career statistics.
// It writes with the previous release's capacity (its limit plus the
// newline it appended), which the loaders accept, so data that release held
// always migrates.
func Remap(dir, backup string, _ *accounts.Store, m accounts.Remap) error {
	if src := filepath.Join(backup, "friends.json"); present(src) {
		s, err := openSocial(storage.File(src), nil, nil)
		if err != nil {
			return err
		}
		next := friendState{Friends: make(map[string]bool, len(s.state.Friends)), Requests: make(map[string]bool, len(s.state.Requests))}
		for _, set := range []struct {
			from, to map[string]bool
			key      func(a, b uint32) string
		}{{s.state.Friends, next.Friends, pair}, {s.state.Requests, next.Requests, directed}} {
			for key, value := range set.from {
				a, b, err := splitPair(key)
				if err == nil {
					a, err = m.PID(a)
				}
				if err == nil {
					b, err = m.PID(b)
				}
				if err != nil {
					return fmt.Errorf("rsvpsp friends: %w", err)
				}
				set.to[set.key(a, b)] = value
			}
		}
		if err := writeJSON(storage.File(filepath.Join(dir, "friends.json")), next, maxFriendsStorage+1); err != nil {
			return err
		}
	}
	if src := filepath.Join(backup, "stats.json"); present(src) {
		c, err := openCareers(storage.File(src), nil, nil)
		if err != nil {
			return err
		}
		stored := make(map[string]career, len(c.players))
		for pid, value := range c.players {
			shared, err := m.PID(pid)
			if err != nil {
				return fmt.Errorf("rsvpsp stats: %w", err)
			}
			stored[strconv.FormatUint(uint64(shared), 10)] = value
		}
		if err := writeJSON(storage.File(filepath.Join(dir, "stats.json")), stored, maxStatsBytes+1); err != nil {
			return err
		}
	}
	return nil
}

func present(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, os.ErrNotExist)
}
