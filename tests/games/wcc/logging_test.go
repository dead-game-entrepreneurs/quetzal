package wcc_test

import (
	"net/netip"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/games/wcc"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/quazaltest"
)

// TestSignInEvents checks the info-level sign-in lines of docs/logging.md.
func TestSignInEvents(t *testing.T) {
	logs := &quazaltest.Logs{}
	dir := t.TempDir()
	quazaltest.Accounts(t, dir, "alpha")
	transport := quazaltest.Transport{Seed: wcc.ChecksumSeed, Payload: "plain"}
	def, err := wcc.DefinitionOn(logs.Logger(), quazaltest.Loopback, 0, 0, storage.Dir(dir), quazaltest.Key(), nil)
	if err != nil {
		t.Fatal(err)
	}
	addresses := quazaltest.Start(t, def)
	endpoints := [2]netip.AddrPort{addresses[0], addresses[1]}

	_, pid := quazaltest.Player(t, endpoints, transport, "alpha", quazaltest.Password("alpha"), 1)
	if r, ok := logs.Find("login accepted", map[string]any{"pid": uint64(pid)}); !ok || r["level"] != "INFO" || r["ip"] == nil || r["conn"] == nil {
		t.Fatalf("login accepted: %v", r)
	}
	if r, ok := logs.Find("ticket accepted", map[string]any{"pid": uint64(pid), "role": "secure"}); !ok || r["level"] != "INFO" {
		t.Fatalf("ticket accepted: %v", r)
	}

	c, _ := quazaltest.Dial(t, endpoints[0], transport, nil)
	if reply := c.Call(10, 1, quazaltest.Args(t, func(w *ddl.Writer) { w.String("nobody") })); reply.Success {
		t.Fatal("unknown account logged in")
	}
	r, ok := logs.Find("login rejected", map[string]any{"user": "nobody"})
	if !ok || r["level"] != "INFO" || r["reason"] != "account unavailable" {
		t.Fatalf("login rejected: %v", r)
	}
	// The refusal is already logged, so the generic RPC line drops to debug.
	if r, ok := logs.Find("rpc rejected", map[string]any{"call_id": uint64(c.CallID()), "port": uint64(c.Addr().Port())}); !ok || r["level"] != "DEBUG" {
		t.Fatalf("rpc rejected: %v", r)
	}
	if r, ok := logs.Find("rpc completed", nil); !ok || r["level"] != "DEBUG" {
		t.Fatalf("rpc completed: %v", r)
	}
}
