package rendezvous

import (
	"sync"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
)

// Tickets is the Kerberos state one tenant's auth and secure roles share:
// issued service tickets, keyed by session key, and each account's credential
// version, which a password change bumps to revoke earlier tickets and proofs.
type Tickets struct {
	mu       sync.Mutex
	issued   map[kerberos.Key]*issuedTicket
	versions map[uint32]uint64
}

// NewTickets returns an empty ticket book for one tenant.
func NewTickets() *Tickets {
	return &Tickets{issued: make(map[kerberos.Key]*issuedTicket), versions: make(map[uint32]uint64)}
}

// revokeLocked invalidates every ticket and proof issued to pid.
func (t *Tickets) revokeLocked(pid uint32) {
	t.versions[pid]++
	for key, issued := range t.issued {
		if issued.pid == pid {
			delete(t.issued, key)
		}
	}
}
