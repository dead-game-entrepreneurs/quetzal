package snowblind

import (
	"bytes"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
)

// A lobby is playing once its round reaches state 2; the round itself is not
// listed separately.
func TestSnapshotMarksLobbyPlayingFromItsRound(t *testing.T) {
	s, peers, urls := sessionFixture(t)
	// A second live connection of the same account is a second session.
	s.registered(prudp.Peer{ID: 99, LocalPort: 13016, Addr: peers[0].Addr}, 1000, urls[0])
	id := createMatch(t, s, peers[0])
	for i, p := range peers[:2] {
		if !bytes.Equal(callMatch(t, s, p, uint32(1000+i), 21, 11, messageArgs(id, "")), []byte{1}) {
			t.Fatal("join")
		}
	}
	waiting := s.snapshot()
	if waiting.PlayersOnline != 4 || waiting.PlayersInLobbies != 2 || len(waiting.Lobbies) != 1 || waiting.Lobbies[0].Playing {
		t.Fatalf("before the round: %+v", waiting)
	}
	round := gathering{Kind: "Gathering", Gathering: ddl.Gathering{Description: "BO3Round", Policy: 1}}
	b, _ := round.encode()
	rid := ddl.NewReader(callMatch(t, s, peers[0], 1000, 21, 1, b)).U32()
	callMatch(t, s, peers[0], 1000, 26, 2, encode(func(w *ddl.Writer) { w.U32(1); w.U32(rid) }))
	callMatch(t, s, peers[0], 1000, 21, 30, encode(func(w *ddl.Writer) { w.U32(rid); w.U32(2) }))
	stats := s.snapshot()
	if len(stats.Lobbies) != 1 {
		t.Fatalf("lobbies %+v", stats.Lobbies)
	}
	lobby := stats.Lobbies[0]
	if !lobby.Playing || lobby.StartedAt.IsZero() || lobby.Players != 2 || lobby.MaxPlayers != 2 ||
		lobby.GameType != "game type 2" || lobby.Map != "map 300" || lobby.Attributes["ranked"] != true || lobby.Attributes["mods"] != 2 {
		t.Fatalf("lobby %+v", lobby)
	}
}
