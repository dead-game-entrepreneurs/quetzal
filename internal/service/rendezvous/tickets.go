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
	// services are the roles of every title using this book; a password
	// change in one retires the account's registrations in all of them.
	services []*Service
}

// perTitleTickets bounds the live tickets one title may hold in the book, so
// one title cannot exhaust admission for the others sharing it.
const perTitleTickets = 65536

// NewTickets returns an empty ticket book for one tenant.
func NewTickets() *Tickets {
	return &Tickets{issued: make(map[kerberos.Key]*issuedTicket), versions: make(map[uint32]uint64)}
}

func (t *Tickets) join(s *Service) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.services = append(t.services, s)
}

// othersLocked is every service sharing the book except self.
func (t *Tickets) othersLocked(self *Service) []*Service {
	var out []*Service
	for _, s := range t.services {
		if s != self {
			out = append(out, s)
		}
	}
	return out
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
