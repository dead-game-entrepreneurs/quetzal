package commandos

import (
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

// The 2026-11-23 US retail attempt sent 37 application bytes: selector 0,
// then a 32-byte RMC body (10/1, call 4, shipped signup-principal String).
// Reproduce only those public fields, without storing the user's capture.
func TestDefaultTransportAcceptsRetailBootstrapLogin(t *testing.T) {
	addresses := startAdapter(t, DefaultConfig().PayloadMode)
	auth := connect(t, addresses[0], nil, "plain")
	auth.call = 3
	reply := auth.ok(10, 1, args(func(w *ddl.Writer) { w.String(signupPrincipal) }))
	r := ddl.NewReader(reply)
	if r.U32() != rmc.Success || r.U32() != accounts.GuestPID {
		t.Fatal("retail-shaped bootstrap login rejected")
	}
}
