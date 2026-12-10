package app

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"testing"
)

type names map[uint32]string

func (n names) NameOf(pid uint32) (string, bool) { s, ok := n[pid]; return s, ok }

func TestWithUsersNamesEveryPIDRecord(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(WithUsers(slog.NewJSONHandler(&out, nil), names{1001: "Example"}))
	log.Info("record pid", "pid", uint32(1001))
	log.With("pid", uint32(1001)).Info("with pid", "x", 1)
	log.Info("unknown pid", "pid", uint32(1002))
	log.Info("guest", "pid", uint32(0))
	log.Info("no pid")
	want := []string{"Example", "Example", "", "", ""}
	if bytes.Count(out.Bytes(), []byte(`"user"`)) != 2 {
		t.Fatalf("user added more than once:\n%s", out.String())
	}
	decoder := json.NewDecoder(&out)
	for i := 0; decoder.More(); i++ {
		var event map[string]any
		if err := decoder.Decode(&event); err != nil {
			t.Fatal(err)
		}
		user, _ := event["user"].(string)
		if user != want[i] {
			t.Fatalf("%s: user %q, want %q", event["msg"], user, want[i])
		}
	}
}
