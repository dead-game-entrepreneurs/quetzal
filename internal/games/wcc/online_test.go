package wcc

import (
	"encoding/binary"
	"testing"
)

func TestStatsReadsTableSettings(t *testing.T) {
	s, _ := testRegistry()
	host, guest := player(s, 1, 1000), player(s, 2, 1001)
	player(s, 3, 1002)
	gid := binary.LittleEndian.Uint32(call(t, s, host, 1000, 21, 1, wccGathering(0, 4, true)))
	call(t, s, host, 1000, 21, 11, cat(u32(gid), str("")))
	call(t, s, guest, 1001, 21, 11, cat(u32(gid), str("")))
	stats := s.stats()
	if stats.PlayersOnline != 3 || stats.PlayersInLobbies != 2 || len(stats.Lobbies) != 1 {
		t.Fatalf("stats %+v", stats)
	}
	lobby := stats.Lobbies[0]
	want := map[string]any{"gathering_class": "WCCGathering", "eye_toy_only": false, "timeout": 30, "private": true, "rating": 0, "tournament": false}
	if lobby.Playing || lobby.Players != 2 || lobby.MaxPlayers != 4 || lobby.GameType != "game rules 3" || lobby.Map != "" || len(lobby.Attributes) != len(want) {
		t.Fatalf("lobby %+v", lobby)
	}
	for key, value := range want {
		if lobby.Attributes[key] != value {
			t.Fatalf("attribute %s = %v, want %v", key, lobby.Attributes[key], value)
		}
	}
}
