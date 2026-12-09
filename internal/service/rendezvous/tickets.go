package rendezvous

import (
	"sync"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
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

var books sync.Map // *accounts.Store -> *Tickets

// TicketsFor returns the ticket book shared by every title that uses store,
// so a password change in one title revokes the account's tickets and proofs
// in all of them. Each ticket is still sealed with its own title's principal
// key, so no title accepts another's tickets.
func TicketsFor(store *accounts.Store) *Tickets {
	book, _ := books.LoadOrStore(store, NewTickets())
	return book.(*Tickets)
}
