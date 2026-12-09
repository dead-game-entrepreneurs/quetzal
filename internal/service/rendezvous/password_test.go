package rendezvous

import (
	"bytes"
	"context"
	"encoding/hex"
	"testing"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

func TestTitleSignupPrincipalAndParameterStayScoped(t *testing.T) {
	f := newFixture(t)
	const principal = "**CuentaCrearCSFv1**"
	policy := SignupPolicy{Name: principal, Password: principal, Parameter: 0}
	opts := f.auth.options
	opts.Signup = &policy
	var err error
	f.auth, err = New(opts)
	if err != nil {
		t.Fatal(err)
	}
	opts.Role = Secure
	f.secure, err = New(opts)
	if err != nil {
		t.Fatal(err)
	}
	policy.Name = "mutated" // Constructor must own a copy of the policy.
	pid, ticket := startAuth(t, f, authPeer(1), principal, kerberos.PasswordKey([]byte(principal), accounts.GuestPID))
	startSecure(t, f, securePeer(2), pid, ticket, 1)
	registerPeer(t, f, securePeer(2))
	initial := kerberos.InitialKey([]byte("synthetic password"))
	signup := func(parameter uint32) []byte {
		return arguments(func(w *ddl.Writer) {
			w.String("commando")
			w.String(hex.EncodeToString(initial[:]))
			w.U32(parameter)
			w.String("")
		})
	}
	if rpc(t, f.secure, securePeer(2), 25, 1, 11, signup(0x20)).Success {
		t.Fatal("accepted another title's signup parameter")
	}
	if !rpc(t, f.secure, securePeer(2), 25, 1, 12, signup(0)).Success {
		t.Fatal("title signup rejected")
	}
	if rpc(t, f.secure, securePeer(2), 21, 1, 13, nil).Success {
		t.Fatal("bootstrap reached gameplay")
	}
	if _, err = f.auth.Connect(context.Background(), authPeer(3), nil); err != nil {
		t.Fatal(err)
	}
	for i, name := range []string{"guest", "**CuentaCrearCSFv2**", "another_long_username"} {
		if rpc(t, f.auth, authPeer(3), 10, 1, uint32(i+1), arguments(func(w *ddl.Writer) { w.String(name) })).Success {
			t.Fatalf("accepted %q", name)
		}
	}
	// The default title still accepts only its own bootstrap identity.
	defaultTitle := newFixture(t)
	if _, err = defaultTitle.auth.Connect(context.Background(), authPeer(1), nil); err != nil {
		t.Fatal(err)
	}
	if rpc(t, defaultTitle.auth, authPeer(1), 10, 1, 1, arguments(func(w *ddl.Writer) { w.String(principal) })).Success {
		t.Fatal("title principal leaked into defaults")
	}
}

func TestPasswordChangePersistsAndRevokesTicketsAndCachedProofs(t *testing.T) {
	f := newFixture(t)
	initial := kerberos.InitialKey([]byte("old synthetic password"))
	account, err := f.store.Create("commando", initial)
	if err != nil {
		t.Fatal(err)
	}
	pid, ticket := startAuth(t, f, authPeer(1), account.Name, kerberos.ExtendInitial(initial, account.PID))
	startSecure(t, f, securePeer(2), pid, ticket, 1)
	registerPeer(t, f, securePeer(2))
	startSecure(t, f, securePeer(3), pid, ticket, 2)
	registerPeer(t, f, securePeer(3))
	next := kerberos.InitialKey([]byte("new synthetic password"))
	args := arguments(func(w *ddl.Writer) { w.String(hex.EncodeToString(next[:])) })
	if rpc(t, f.secure, securePeer(2), 25, 4, 11, args).Success {
		t.Fatal("password change enabled without title opt-in")
	}
	f.secure.options.EnablePasswordChange = true
	if rpc(t, f.secure, securePeer(2), 25, 4, 12, arguments(func(w *ddl.Writer) { w.String("not a hash") })).Success {
		t.Fatal("malformed password accepted")
	}
	if !rpc(t, f.secure, securePeer(3), 25, 17, 11, arguments(func(w *ddl.Writer) { w.String("Online") })).Success {
		t.Fatal("second proof rejected before change")
	}
	disconnects := 0
	f.secure.options.GameDisconnect = func(_ prudp.Peer, pid uint32) {
		if pid != account.PID {
			t.Fatal("wrong identity")
		}
		disconnects++
	}
	changed := rpc(t, f.secure, securePeer(2), 25, 4, 13, args)
	if !changed.Success || !bytes.Equal(changed.Payload, []byte{1}) {
		t.Fatalf("password result %+v", changed)
	}
	if disconnects != 2 {
		t.Fatalf("revoked %d registrations", disconnects)
	}
	// The other session is closed, down to its transport connection; the
	// changing one stays connected only to receive the reply.
	if f.secure.peers[peerKey(securePeer(3))] != nil {
		t.Fatal("revoked session kept its connection")
	}
	retired := false
	for _, message := range f.secure.DrainOutbound() {
		if message.Retire && message.Peer == securePeer(3) {
			retired = true
		} else if message.Peer == securePeer(2) && message.Retire {
			t.Fatal("changing session's transport retired before its reply")
		}
	}
	if !retired {
		t.Fatal("revoked session's transport not retired")
	}
	if rpc(t, f.secure, securePeer(2), 25, 17, 14, arguments(func(w *ddl.Writer) { w.String("Online") })).Success {
		t.Fatal("changing session retained proof")
	}
	connect, err := kerberos.BuildConnect(ticket.Ticket, ticket.SessionKey, kerberos.Challenge{PrincipalID: pid, Nonce: 3})
	if err != nil {
		t.Fatal(err)
	}
	if _, err = f.secure.Connect(context.Background(), securePeer(4), connect); err == nil {
		t.Fatal("old ticket still accepted")
	}
	reloaded, err := accounts.Open(f.path)
	if err != nil {
		t.Fatal(err)
	}
	got, ok := reloaded.Lookup(account.Name)
	if !ok || got.InitialKey != next {
		t.Fatal("new initial hash not persisted")
	}
	pid, newTicket := startAuth(t, f, authPeer(5), account.Name, kerberos.ExtendInitial(next, pid))
	startSecure(t, f, securePeer(6), pid, newTicket, 4)
	registerPeer(t, f, securePeer(6))
	f.secure.Disconnect(securePeer(2))
	f.secure.Disconnect(securePeer(3))
	if disconnects != 2 {
		t.Fatal("revoked connection cleanup repeated")
	}
}

func TestFailedPasswordPersistencePreservesOldProof(t *testing.T) {
	f := newFixture(t)
	f.secure.options.EnablePasswordChange = true
	initial := kerberos.InitialKey([]byte("synthetic password"))
	account, err := f.store.Create("commando", initial)
	if err != nil {
		t.Fatal(err)
	}
	pid, ticket := startAuth(t, f, authPeer(1), account.Name, kerberos.ExtendInitial(initial, account.PID))
	startSecure(t, f, securePeer(2), pid, ticket, 1)
	registerPeer(t, f, securePeer(2))
	readOnlyStore(t, f)
	next := kerberos.InitialKey([]byte("different synthetic password"))
	if rpc(t, f.secure, securePeer(2), 25, 4, 11, arguments(func(w *ddl.Writer) { w.String(hex.EncodeToString(next[:])) })).Success {
		t.Fatal("failed persistence reported success")
	}
	got, _ := f.store.Lookup(account.Name)
	if got.InitialKey != initial {
		t.Fatal("failed write changed password")
	}
	if !rpc(t, f.secure, securePeer(2), 25, 17, 12, arguments(func(w *ddl.Writer) { w.String("Online") })).Success {
		t.Fatal("failed write revoked proof")
	}
}

// Titles sharing an account store share its ticket book: a password change
// in one title revokes tickets another title issued, and no title accepts a
// ticket sealed with another title's principal key.
func TestPasswordChangeRevokesTicketsAcrossTitles(t *testing.T) {
	a := newFixture(t)
	a.secure.options.EnablePasswordChange = true
	b := &fixture{store: a.store, now: a.now, path: a.path}
	for i := range b.serverKey {
		b.serverKey[i] = byte(i + 99)
	}
	opts := a.auth.options
	opts.PrincipalKey = b.serverKey
	var err error
	if b.auth, err = New(opts); err != nil {
		t.Fatal(err)
	}
	opts.Role, opts.SecurePort = Secure, 0
	if b.secure, err = New(opts); err != nil {
		t.Fatal(err)
	}
	initial := kerberos.InitialKey([]byte("synthetic password"))
	account, err := a.store.Create("shared", initial)
	if err != nil {
		t.Fatal(err)
	}
	key := kerberos.ExtendInitial(initial, account.PID)
	connect := func(f *fixture, peer prudp.Peer, pid uint32, ticket kerberos.ServiceTicketEnvelope, nonce uint32) error {
		payload, err := kerberos.BuildConnect(ticket.Ticket, ticket.SessionKey, kerberos.Challenge{PrincipalID: pid, Nonce: nonce})
		if err != nil {
			t.Fatal(err)
		}
		_, err = f.secure.Connect(context.Background(), peer, payload)
		return err
	}
	pidB, ticketB := startAuth(t, b, authPeer(20), account.Name, key)
	pidA, ticketA := startAuth(t, a, authPeer(21), account.Name, key)
	if connect(b, securePeer(22), pidA, ticketA, 1) == nil {
		t.Fatal("title B accepted title A's ticket")
	}
	startSecure(t, a, securePeer(23), pidA, ticketA, 2)
	registerPeer(t, a, securePeer(23))
	next := kerberos.InitialKey([]byte("another synthetic password"))
	if !rpc(t, a.secure, securePeer(23), 25, 4, 30, arguments(func(w *ddl.Writer) { w.String(hex.EncodeToString(next[:])) })).Success {
		t.Fatal("password change failed")
	}
	if connect(b, securePeer(24), pidB, ticketB, 3) == nil {
		t.Fatal("title B accepted a ticket issued before the password change")
	}
}

// Another title sharing the ticket book retires the account's registration
// after a password change elsewhere, and delivers it nothing meanwhile.
func TestPasswordChangeRetiresRegistrationsInOtherTitles(t *testing.T) {
	f := newFixture(t)
	initial := kerberos.InitialKey([]byte("old synthetic password"))
	account, err := f.store.Create("commando", initial)
	if err != nil {
		t.Fatal(err)
	}
	disconnected := make(chan uint32, 4)
	opts := f.secure.options
	opts.Title = "other"
	opts.GameDisconnect = func(_ prudp.Peer, pid uint32) { disconnected <- pid }
	opts.GameServerCalls = func() []ServerCall {
		return []ServerCall{{Peer: securePeer(5), Protocol: 14, Method: 1}}
	}
	other, err := New(opts)
	if err != nil {
		t.Fatal(err)
	}
	g := &fixture{store: f.store, auth: f.auth, secure: other, now: f.now, path: f.path, serverKey: f.serverKey}
	pid, ticket := startAuth(t, f, authPeer(1), account.Name, kerberos.ExtendInitial(initial, account.PID))
	startSecure(t, f, securePeer(2), pid, ticket, 1)
	registerPeer(t, f, securePeer(2))
	startSecure(t, g, securePeer(5), pid, ticket, 2)
	registerPeer(t, g, securePeer(5))
	if len(other.DrainOutbound()) != 1 {
		t.Fatal("registered peer got no server call before the change")
	}
	f.secure.options.EnablePasswordChange = true
	next := kerberos.InitialKey([]byte("new synthetic password"))
	if !rpc(t, f.secure, securePeer(2), 25, 4, 11, arguments(func(w *ddl.Writer) { w.String(hex.EncodeToString(next[:])) })).Success {
		t.Fatal("password change failed")
	}
	// Whether or not the other title has retired the account yet, it sends
	// the revoked peer no call; it only closes the connection.
	drained := other.DrainOutbound()
	select {
	case got := <-disconnected:
		if got != pid {
			t.Fatalf("disconnected PID %d", got)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("other title kept the registration")
	}
	// The transport drops the connection, with any packets it is resending.
	drained = append(drained, other.DrainOutbound()...)
	if len(drained) != 1 || !drained[0].Retire || drained[0].Peer != securePeer(5) {
		t.Fatalf("outbound after the change %+v", drained)
	}
}

// A message queued before credentials were revoked is not delivered.
func TestDrainSkipsQueuedMessagesForRevokedPeers(t *testing.T) {
	f := newFixture(t)
	initial := kerberos.InitialKey([]byte("old synthetic password"))
	account, err := f.store.Create("commando", initial)
	if err != nil {
		t.Fatal(err)
	}
	pid, ticket := startAuth(t, f, authPeer(1), account.Name, kerberos.ExtendInitial(initial, account.PID))
	startSecure(t, f, securePeer(2), pid, ticket, 1)
	registerPeer(t, f, securePeer(2))
	f.secure.mu.Lock()
	f.secure.outbound = append(f.secure.outbound, prudp.OutboundMessage{Peer: securePeer(2), Payload: []byte{1}})
	f.secure.mu.Unlock()
	f.secure.options.Tickets.mu.Lock()
	f.secure.options.Tickets.revokeLocked(pid)
	f.secure.options.Tickets.mu.Unlock()
	if got := f.secure.DrainOutbound(); len(got) != 0 {
		t.Fatalf("delivered %+v to a revoked peer", got)
	}
}
