package snowblind

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/dead-game-entrepreneurs/quetzal/internal/service/ranking"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

// Remap re-keys Snowblind's pre-global state files in backup to the shared
// account PIDs and names and writes them to dir: the BO3Stats ranking
// record, clans (founders, members, officers, unread notices, invitations,
// declines and notice authors), friends and blocks, and stat round receipts.
// old is the title's pre-global account store, used to validate the files.
// It writes with the previous release's capacity (its limit plus the
// newline it appended), which the loaders accept, so data that release held
// always migrates.
func Remap(dir, backup string, old *accounts.Store, m accounts.Remap) error {
	if err := ranking.Remap(storage.File(filepath.Join(backup, "ranking.json")), storage.File(filepath.Join(dir, "ranking.json")), rankingSpec, m); err != nil {
		return fmt.Errorf("Snowblind %w", err)
	}
	for _, step := range []func(string, string, *accounts.Store, accounts.Remap) error{remapClans, remapFriends, remapStats} {
		if err := step(dir, backup, old, m); err != nil {
			return err
		}
	}
	return nil
}

func exists(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, os.ErrNotExist)
}

func remapClans(dir, backup string, old *accounts.Store, m accounts.Remap) error {
	src := filepath.Join(backup, "clans.json")
	if !exists(src) {
		return nil
	}
	s, err := openClans(storage.File(src), old)
	if err != nil {
		return fmt.Errorf("Snowblind clans: %w", err)
	}
	records := make([]clanRecord, len(s.records))
	for i, clan := range s.records {
		clan.Members = append([]uint32(nil), clan.Members...)
		clan.Officers = append([]uint32(nil), clan.Officers...)
		clan.Unread = append([]uint32(nil), clan.Unread...)
		clan.Notices = append([]clanNotice(nil), clan.Notices...)
		if clan.FounderPID, err = m.PID(clan.FounderPID); err != nil {
			return fmt.Errorf("Snowblind clans: %w", err)
		}
		for _, list := range [][]uint32{clan.Members, clan.Officers, clan.Unread} {
			if err := m.List(list); err != nil {
				return fmt.Errorf("Snowblind clans: %w", err)
			}
		}
		for j := range clan.Notices {
			clan.Notices[j].Author = m.Name(clan.Notices[j].Author)
		}
		records[i] = clan
	}
	invitations := append([]clanInvitation(nil), s.invitations...)
	for i := range invitations {
		if invitations[i].From, err = m.PID(invitations[i].From); err != nil {
			return fmt.Errorf("Snowblind clan invitations: %w", err)
		}
		if invitations[i].To, err = m.PID(invitations[i].To); err != nil {
			return fmt.Errorf("Snowblind clan invitations: %w", err)
		}
	}
	declined := append([]uint32(nil), s.declined...)
	if err := m.List(declined); err != nil {
		return fmt.Errorf("Snowblind clan declines: %w", err)
	}
	return saveState(storage.File(filepath.Join(dir, "clans.json")), clanDisk{Version: 1, Clans: records, Invitations: invitations, Declined: declined}, maxClanStateBytes+1)
}

func remapFriends(dir, backup string, old *accounts.Store, m accounts.Remap) error {
	src := filepath.Join(backup, "friends.json")
	if !exists(src) {
		return nil
	}
	s, err := openFriends(storage.File(src), old)
	if err != nil {
		return fmt.Errorf("Snowblind friends: %w", err)
	}
	next := friendDisk{Version: s.state.Version, Edges: make([]friendEdge, len(s.state.Edges)), Blocks: make([]friendBlock, len(s.state.Blocks))}
	for i, edge := range s.state.Edges {
		if edge.From, err = m.PID(edge.From); err == nil {
			edge.To, err = m.PID(edge.To)
		}
		if err != nil {
			return fmt.Errorf("Snowblind friends: %w", err)
		}
		next.Edges[i] = edge
	}
	for i, block := range s.state.Blocks {
		if block.From, err = m.PID(block.From); err == nil {
			block.To, err = m.PID(block.To)
		}
		if err != nil {
			return fmt.Errorf("Snowblind blocks: %w", err)
		}
		next.Blocks[i] = block
	}
	return saveState(storage.File(filepath.Join(dir, "friends.json")), next, maxFriendStateBytes+1)
}

func remapStats(dir, backup string, old *accounts.Store, m accounts.Remap) error {
	src := filepath.Join(backup, "stats.json")
	if !exists(src) {
		return nil
	}
	s, err := openStats(storage.File(src), func(pid uint32) bool { _, ok := old.LookupPID(pid); return ok })
	if err != nil {
		return fmt.Errorf("Snowblind stats: %w", err)
	}
	next := statsDisk{Version: s.state.Version, Rounds: make(map[string]statRound, len(s.state.Rounds))}
	for key, round := range s.state.Rounds {
		round.Participants = append([]uint32(nil), round.Participants...)
		if err := m.List(round.Participants); err != nil {
			return fmt.Errorf("Snowblind stats: %w", err)
		}
		reports := make(map[uint32]statReceipt, len(round.Reports))
		for pid, receipt := range round.Reports {
			shared, err := m.PID(pid)
			if err != nil {
				return fmt.Errorf("Snowblind stats: %w", err)
			}
			receipt.Summary = append([]summaryRow(nil), receipt.Summary...)
			for i := range receipt.Summary {
				if receipt.Summary[i].PID, err = m.PID(receipt.Summary[i].PID); err != nil {
					return fmt.Errorf("Snowblind stats: %w", err)
				}
			}
			reports[shared] = receipt
		}
		round.Reports = reports
		next.Rounds[key] = round
	}
	return saveState(storage.File(filepath.Join(dir, "stats.json")), next, maxStatsStateBytes+1)
}
