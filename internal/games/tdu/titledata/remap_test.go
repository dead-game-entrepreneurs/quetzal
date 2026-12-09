package titledata

import (
	"path/filepath"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

func TestRemapRekeysStatsNamesAndChallengeOwners(t *testing.T) {
	src := filepath.Join(t.TempDir(), "title-data.json")
	dst := filepath.Join(t.TempDir(), "title-data.json")
	before := diskState{Version: diskVersion, NextFile: 2,
		Games:  map[uint32]GameStats{1000: {Name: "Ace", Counter: 3}},
		Events: map[string]EventStats{eventKey(1000, 7): {EventID: 7, Name: "Ace", Values: [4]uint32{1, 2, 3, 4}}},
		Files:  map[uint32]File{1: {Owner: 1000, Stats: FileStats{ID: 1, Creator: "Ace"}, Data: []byte{1, 2}}}}
	if err := (&Store{doc: storage.File(src)}).persist(before); err != nil {
		t.Fatal(err)
	}
	m := accounts.Remap{PIDs: map[uint32]uint32{1000: 1042}, Names: map[string]string{"Ace": "Ace_tdu"}}
	if err := Remap(storage.File(src), storage.File(dst), m); err != nil {
		t.Fatal(err)
	}
	after, err := Open(storage.File(dst))
	if err != nil {
		t.Fatal(err)
	}
	if g, ok := after.data.Games[1042]; !ok || g.Name != "Ace_tdu" || g.Counter != 3 || len(after.data.Games) != 1 {
		t.Fatalf("games %v", after.data.Games)
	}
	if e, ok := after.data.Events[eventKey(1042, 7)]; !ok || e.Name != "Ace_tdu" || e.Values != [4]uint32{1, 2, 3, 4} || len(after.data.Events) != 1 {
		t.Fatalf("events %v", after.data.Events)
	}
	if f := after.data.Files[1]; f.Owner != 1042 || f.Stats.Creator != "Ace_tdu" || string(f.Data) != "\x01\x02" {
		t.Fatalf("file %+v", f)
	}
	if err := Remap(storage.File(src), storage.File(dst), accounts.Remap{PIDs: map[uint32]uint32{}}); err == nil {
		t.Fatal("re-keyed data for an unknown PID")
	}
}
