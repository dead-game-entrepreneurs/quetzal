package tdu

import (
	"strconv"
	"sync"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/tdu/sessionmaster"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
)

// onlineSet holds the ticket-proven named registrations on the secure server,
// for /api/v1/stats.
type onlineSet struct {
	mu    sync.Mutex
	conns map[onlineKey]uint32
}

type onlineKey struct {
	port uint16
	peer uint64
}

func newOnlineSet() *onlineSet { return &onlineSet{conns: map[onlineKey]uint32{}} }

func (p *onlineSet) registered(peer prudp.Peer, pid uint32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	p.conns[onlineKey{peer.LocalPort, peer.ID}] = pid
}

func (p *onlineSet) disconnect(peer prudp.Peer, pid uint32) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.conns[onlineKey{peer.LocalPort, peer.ID}] == pid {
		delete(p.conns, onlineKey{peer.LocalPort, peer.ID})
	}
}

func (p *onlineSet) count() int {
	p.mu.Lock()
	defer p.mu.Unlock()
	pids := map[uint32]bool{}
	for _, pid := range p.conns {
		pids[pid] = true
	}
	return len(pids)
}

// stats reports native sessions as lobbies. Membership lives in the native
// peers, so players come from the host's reported occupancy and the number in
// lobbies is their sum, at most the players online. Nothing marks a race as
// started. See the Stats section of docs/games/tdu/sessionmaster.md.
func stats(online *onlineSet, sessions *sessionmaster.Service) game.Stats {
	out := game.Stats{PlayersOnline: online.count()}
	if sessions == nil {
		return out
	}
	occupied := 0
	for _, session := range sessions.Snapshot() {
		kind := "FreeRide"
		if session.Kind == sessionmaster.GenericSession {
			kind = "generic session"
		}
		occupied += int(session.Occupancy)
		out.Lobbies = append(out.Lobbies, game.Lobby{ID: strconv.FormatUint(uint64(session.ID), 10), Players: int(session.Occupancy),
			MaxPlayers: int(session.Capacity), GameType: kind, Attributes: map[string]any{}})
	}
	out.PlayersInLobbies = min(occupied, out.PlayersOnline)
	return out
}
