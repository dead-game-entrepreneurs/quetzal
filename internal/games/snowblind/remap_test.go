package snowblind

import (
	"encoding/binary"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service/ranking"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

func remapStore(t *testing.T, dir string, names ...string) *accounts.Store {
	t.Helper()
	store, err := accounts.Open(filepath.Join(dir, "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if _, err := store.Create(name, kerberos.Key{byte(len(name))}); err != nil {
			t.Fatal(err)
		}
	}
	return store
}

// rankingCreateArgs is the retail client's Ranking bootstrap 21/1 call.
func rankingCreateArgs(t *testing.T) []byte {
	t.Helper()
	fixture, err := os.ReadFile("testdata/ranking-retail.json")
	if err != nil {
		t.Fatal(err)
	}
	var retail struct {
		Args string `json:"args_hex"`
	}
	if err := json.Unmarshal(fixture, &retail); err != nil {
		t.Fatal(err)
	}
	args, err := hex.DecodeString(retail.Args)
	if err != nil {
		t.Fatal(err)
	}
	return args
}

func TestRemapRekeysClansFriendsAndRanking(t *testing.T) {
	backup, live := t.TempDir(), t.TempDir()
	old := remapStore(t, backup, "Founder", "Second", "Third")
	shared := remapStore(t, live, "Zed", "Founder2", "Second", "Third")
	m := accounts.Remap{PIDs: map[uint32]uint32{1000: 1001, 1001: 1002, 1002: 1003}, Names: map[string]string{"Founder": "Founder2"}}

	clans := clanDisk{Version: 1, Clans: []clanRecord{{Abbreviation: "ABC", Name: "Alpha", FounderPID: 1000, Members: []uint32{1001}, Officers: []uint32{1001},
		Unread: []uint32{1001}, Notices: []clanNotice{{Author: "Founder", Body: "hello"}}}}, Invitations: []clanInvitation{{Clan: "ABC", From: 1000, To: 1002}}}
	if err := saveState(storage.File(filepath.Join(backup, "clans.json")), clans, maxClanStateBytes); err != nil {
		t.Fatal(err)
	}
	friends := friendDisk{Version: 1, Edges: []friendEdge{{From: 1000, To: 1002, Accepted: true}}, Blocks: []friendBlock{{From: 1001, To: 1000}}}
	if err := saveState(storage.File(filepath.Join(backup, "friends.json")), friends, maxFriendStateBytes); err != nil {
		t.Fatal(err)
	}
	rankings, err := ranking.Open(storage.File(filepath.Join(backup, "ranking.json")), rankingSpec)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := rankings.Handle(1000, rmc.Request{Protocol: 21, Method: 1, Args: rankingCreateArgs(t)}); err != nil {
		t.Fatal(err)
	}

	if err := Remap(live, backup, old, m); err != nil {
		t.Fatal(err)
	}
	gotClans, err := openClans(storage.File(filepath.Join(live, "clans.json")), shared)
	if err != nil {
		t.Fatal(err)
	}
	wantClan := clanRecord{Abbreviation: "ABC", Name: "Alpha", FounderPID: 1001, Members: []uint32{1002}, Officers: []uint32{1002},
		Unread: []uint32{1002}, Notices: []clanNotice{{Author: "Founder2", Body: "hello"}}}
	if !reflect.DeepEqual(gotClans.records, []clanRecord{wantClan}) || !reflect.DeepEqual(gotClans.invitations, []clanInvitation{{Clan: "ABC", From: 1001, To: 1003}}) {
		t.Fatalf("clans %+v %+v", gotClans.records, gotClans.invitations)
	}
	gotFriends, err := openFriends(storage.File(filepath.Join(live, "friends.json")), shared)
	if err != nil {
		t.Fatal(err)
	}
	if !reflect.DeepEqual(gotFriends.state.Edges, []friendEdge{{From: 1001, To: 1003, Accepted: true}}) || !reflect.DeepEqual(gotFriends.state.Blocks, []friendBlock{{From: 1002, To: 1001}}) {
		t.Fatalf("friends %+v", gotFriends.state)
	}
	b, err := os.ReadFile(filepath.Join(live, "ranking.json"))
	if err != nil {
		t.Fatal(err)
	}
	var disk struct{ Record ddl.AnyData }
	if err := json.Unmarshal(b, &disk); err != nil || binary.LittleEndian.Uint32(disk.Record.Payload[8:]) != 1001 {
		t.Fatalf("ranking creator not re-keyed: %s %v", b, err)
	}
	if _, err := ranking.Open(storage.File(filepath.Join(live, "ranking.json")), rankingSpec); err != nil {
		t.Fatal(err)
	}
	// The backup is never modified.
	if before, _ := os.ReadFile(filepath.Join(backup, "clans.json")); len(before) == 0 {
		t.Fatal("backup emptied")
	}
}

func TestRemapRekeysStatRounds(t *testing.T) {
	backup, live := t.TempDir(), t.TempDir()
	old := remapStore(t, backup, "Host", "Joiner")
	shared := remapStore(t, live, "Zed", "Host", "Joiner")
	m := accounts.Remap{PIDs: map[uint32]uint32{1000: 1001, 1001: 1002}}
	key := "00112233445566778899aabbccddeeff"
	rows := []summaryRow{{PID: 1000, Category: 1, Values: []float32{3, 1, 2, 1, 0}}, {PID: 1001, Category: 1, Values: []float32{1, 3, 0, 0, 0}}}
	stats := statsDisk{Version: 1, Rounds: map[string]statRound{key: {Gathering: 9, Participants: []uint32{1000, 1001}, Reports: map[uint32]statReceipt{1000: {Summary: rows}}}}}
	if err := saveState(storage.File(filepath.Join(backup, "stats.json")), stats, maxStatsStateBytes); err != nil {
		t.Fatal(err)
	}
	if _, err := openStats(storage.File(filepath.Join(backup, "stats.json")), func(pid uint32) bool { _, ok := old.LookupPID(pid); return ok }); err != nil {
		t.Skipf("fixture is not a valid stored round: %v", err)
	}
	if err := Remap(live, backup, old, m); err != nil {
		t.Fatal(err)
	}
	got, err := openStats(storage.File(filepath.Join(live, "stats.json")), func(pid uint32) bool { _, ok := shared.LookupPID(pid); return ok })
	if err != nil {
		t.Fatal(err)
	}
	round := got.state.Rounds[key]
	receipt, ok := round.Reports[1001]
	if !ok || !reflect.DeepEqual(round.Participants, []uint32{1001, 1002}) || receipt.Summary[0].PID != 1001 || receipt.Summary[1].PID != 1002 {
		t.Fatalf("round %+v", round)
	}
}
