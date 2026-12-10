package quazaltest

import (
	"encoding/hex"
	"flag"
	"fmt"
	"net/netip"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

var update = flag.Bool("update", false, "rewrite routing golden files")

// Protocols and Methods are the RMC routing matrix: every Quazal protocol
// any supported title is known to use, plus neighbours, with methods 1..48.
var (
	Protocols = []byte{1, 3, 10, 11, 12, 14, 15, 18, 19, 20, 21, 23, 24, 25, 26, 27, 30, 50, 51, 55, 60, 101, 102, 103, 104, 105, 109, 112, 115}
	Methods   = func() []uint32 {
		var m []uint32
		for i := uint32(1); i <= 48; i++ {
			m = append(m, i)
		}
		return m
	}()
)

// Route records how a client's connection answers each protocol/method with
// empty arguments: the reply payload, or the logged rejection reason. It pins
// which service owns each call while code moves between packages.
func Route(t testing.TB, logs *Logs, label string, c *Client, protocols []byte, methods []uint32) []string {
	t.Helper()
	var lines []string
	for _, protocol := range protocols {
		for _, method := range methods {
			reply := c.Call(protocol, method, nil)
			outcome := ""
			if reply.Success {
				outcome = "ok " + hex.EncodeToString(reply.Payload)
			} else {
				record, ok := logs.Find("rpc rejected", map[string]any{"call_id": uint64(c.CallID()), "port": uint64(c.Addr().Port())})
				reason := "?"
				if ok {
					reason = fmt.Sprint(record["reason"])
				}
				outcome = fmt.Sprintf("err %#x %s", reply.ErrorCode, reason)
			}
			lines = append(lines, fmt.Sprintf("%s %d/%d %s", label, protocol, method, outcome))
		}
	}
	return lines
}

// Golden compares lines with testdata/<name>.golden, rewriting it under
// -update.
func Golden(t testing.TB, name string, lines []string) {
	t.Helper()
	path := filepath.Join("testdata", name+".golden")
	got := strings.Join(lines, "\n") + "\n"
	if *update {
		if err := os.MkdirAll("testdata", 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(path, []byte(got), 0o644); err != nil {
			t.Fatal(err)
		}
		return
	}
	want, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("%v (run with -update to create it)", err)
	}
	if string(want) == got {
		return
	}
	wantLines := strings.Split(strings.TrimSuffix(string(want), "\n"), "\n")
	for i := 0; i < max(len(wantLines), len(lines)); i++ {
		var w, g string
		if i < len(wantLines) {
			w = wantLines[i]
		}
		if i < len(lines) {
			g = lines[i]
		}
		if w != g {
			t.Errorf("routing line %d\n want %s\n  got %s", i+1, w, g)
		}
	}
}

// Matrix runs the routing matrix on an auth connection, a registered guest
// and the registered named account "alpha" (see Accounts).
func Matrix(t testing.TB, logs *Logs, endpoints [2]netip.AddrPort, tr Transport, guestName, guestPassword string) []string {
	t.Helper()
	auth, _ := Dial(t, endpoints[0], tr, nil)
	lines := Route(t, logs, "auth", auth, []byte{3, 10, 11, 21, 25}, Methods[:8])
	pid, ticket, _ := Login(t, endpoints[0], tr, guestName, guestPassword)
	guest := Secure(t, endpoints[1], tr, pid, ticket, 7)
	guest.Register()
	lines = append(lines, Route(t, logs, "guest", guest, Protocols, Methods)...)
	named, _ := Player(t, endpoints, tr, "alpha", Password("alpha"), 8)
	return append(lines, Route(t, logs, "named", named, Protocols, Methods)...)
}
