// Package rendezvous is the Quazal Rendez-Vous core every title shares: the
// authentication server (TicketGranting, protocol 10) and the secure server
// (SecureConnection 11, AccountManagement 25 and NATTraversal 3), with the
// connection table, Kerberos ticket proofs, per-connection reply cache and
// server-initiated calls. Titles plug their own protocols in through
// Options.GameRPC (a service.Router) and lifecycle hooks; see internal/title.
package rendezvous

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/netip"
	"strings"
	"sync"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
)

type Role uint8

const (
	Auth Role = iota + 1
	Secure
)

func (r Role) String() string {
	switch r {
	case Auth:
		return "auth"
	case Secure:
		return "secure"
	}
	return fmt.Sprintf("role(%d)", uint8(r))
}

// loggedError is a refusal its handler already logged at info (docs/logging.md),
// so Handle records the RPC at debug instead of logging it again.
type loggedError struct{ error }

func (e loggedError) Unwrap() error { return e.error }

type Options struct {
	Role         Role
	PublicIP     netip.Addr
	SecurePort   uint16
	ServerPID    uint32
	PrincipalKey kerberos.Key
	Store        *accounts.Store
	// Title keys this title's profile records in the shared store; empty
	// means accounts.LegacyTitle.
	Title string
	// Names is the title's account-name rule, checked at login and signup.
	// The shared store accepts the union of every title's rule.
	Names accounts.NamePolicy
	// Tickets is shared by the tenant's auth and secure roles (NewTickets).
	Tickets             *Tickets
	Log                 *slog.Logger
	Random              io.Reader
	Now                 func() time.Time
	TicketTTL           time.Duration
	ValidateAccountData func(public, private ddl.AnyData) error
	// Signup selects the shipped account-creation principal and request policy.
	// Nil preserves the existing SDK guest identity and parameter 0x20.
	Signup *SignupPolicy
	// EnablePasswordChange opts into AccountManagement 25/4 (String -> bool).
	EnablePasswordChange bool
	// RegisteredURLScheme selects the client's returned StationURL scheme.
	// Empty defaults to prudp; prudps is available for titles that require it.
	RegisteredURLScheme string
	// SingleRegistration retires an older named-account registration only
	// after a fresh ticket-proven connection successfully registers. Titles
	// that allow simultaneous registrations leave this disabled.
	SingleRegistration bool
	// GameRPC requires registration and ticket proof. Guests are denied unless
	// AllowGuestGameRPC explicitly allows that operation.
	GameRPC func(peer prudp.Peer, pid uint32, request rmc.Request) ([]byte, error)
	// AllowGuestGameRPC applies only to title RPCs handled by GameRPC, after
	// registration and ticket proof. Nil preserves named-account-only access.
	AllowGuestGameRPC     func(request rmc.Request) bool
	GameDisconnect        func(peer prudp.Peer, pid uint32)
	GameStatus            func(peer prudp.Peer, pid uint32, status string)
	GameRegistered        func(peer prudp.Peer, pid uint32, url string)
	GameProbe             func(peer prudp.Peer, pid uint32, urls []string) ([]prudp.Peer, error)
	GameConnectionURLs    func(peer prudp.Peer, pid, connectionID, targetPID uint32) ([]string, error)
	GameProbeInstructions func() []ProbeInstruction
	// GameServerCalls optionally supplies other title-authorized server-to-
	// client calls (for example notification events). They are drained with
	// probe instructions, only to live, ticket-proven, registered named peers.
	// Replies are not correlated and are ignored like other unsolicited replies.
	GameServerCalls func() []ServerCall
}

// SignupPolicy is title configuration, never an ordinary player account.
// The bootstrap principal remains limited to registered guest operations.
type SignupPolicy struct {
	Name, Password string
	Parameter      uint32
}

type peerID struct {
	port uint16
	id   uint64
}

func peerKey(peer prudp.Peer) peerID { return peerID{peer.LocalPort, peer.ID} }

type callID struct {
	protocol byte
	call     uint32
}
type cachedCall struct {
	digest [32]byte
	reply  []byte
}
type peerState struct {
	peer                     prudp.Peer
	pid                      uint32
	guest, proof, registered bool
	connectionID             uint32
	status                   string
	handshake                [32]byte
	connectReply             []byte
	cache                    map[callID]cachedCall
	order                    []callID
	stationURL               string
	probes                   map[uint32]time.Time
	credentialVersion        uint64
}
type issuedTicket struct {
	title             string
	pid, destination  uint32
	guest             bool
	digest            [32]byte
	expires           time.Time
	nonces            map[uint32]peerID
	credentialVersion uint64
}

// Service implements the authentication or secure-RDV role without binding sockets.
// Both roles must share one Store and the same backend service-principal key.
// The stock SDK bootstrap value embedded in the retail client, not an operator secret.
const guestPassword = "h7fyctiuucf"

type Service struct {
	mu        sync.Mutex
	options   Options
	peers     map[peerID]*peerState
	guestKey  kerberos.Key
	outbound  []prudp.OutboundMessage
	nextProbe uint32
}

var _ prudp.Handler = (*Service)(nil)

func New(options Options) (*Service, error) {
	policy := SignupPolicy{Name: accounts.GuestName, Password: guestPassword, Parameter: 0x20}
	if options.Signup != nil {
		policy = *options.Signup
	}
	if len(policy.Name) < 3 || len(policy.Name) > 128 || len(policy.Password) == 0 || len(policy.Password) > 128 {
		return nil, errors.New("quazal: invalid signup principal")
	}
	for _, b := range []byte(policy.Name) {
		if b < 0x21 || b > 0x7e {
			return nil, errors.New("quazal: invalid signup principal name")
		}
	}
	if options.Store != nil {
		if _, exists := options.Store.Lookup(policy.Name); exists {
			return nil, errors.New("quazal: signup principal conflicts with a player")
		}
	}
	options.Signup = &policy
	if options.Role != Auth && options.Role != Secure {
		return nil, errors.New("quazal: invalid role")
	}
	options.PublicIP = options.PublicIP.Unmap()
	if !options.PublicIP.Is4() || options.PublicIP.IsUnspecified() {
		return nil, errors.New("quazal: usable public IPv4 address required")
	}
	if options.RegisteredURLScheme == "" {
		options.RegisteredURLScheme = "prudp"
	}
	if options.RegisteredURLScheme != "prudp" && options.RegisteredURLScheme != "prudps" {
		return nil, errors.New("quazal: registered StationURL scheme must be prudp or prudps")
	}
	if options.Role == Auth && options.SecurePort == 0 {
		return nil, errors.New("quazal: auth role requires the advertised secure port")
	}
	if options.Store == nil || options.PrincipalKey == (kerberos.Key{}) {
		return nil, errors.New("quazal: shared account store and nonzero principal key required")
	}
	if options.Tickets == nil {
		return nil, errors.New("quazal: shared ticket book required")
	}
	if options.Title == "" {
		options.Title = accounts.LegacyTitle
	}
	if err := options.Store.ReservePID(options.ServerPID); err != nil {
		return nil, err
	}
	if options.Log == nil {
		options.Log = slog.Default()
	}
	if options.Random == nil {
		options.Random = rand.Reader
	}
	if options.Now == nil {
		options.Now = time.Now
	}
	if options.TicketTTL == 0 {
		options.TicketTTL = 15 * time.Minute
	}
	if options.TicketTTL < 0 || options.TicketTTL > 24*time.Hour {
		return nil, errors.New("quazal: ticket lifetime must be positive and at most 24 hours")
	}
	s := &Service{options: options, peers: make(map[peerID]*peerState), guestKey: kerberos.PasswordKey([]byte(policy.Password), accounts.GuestPID)}
	options.Tickets.join(s)
	return s, nil
}

func (s *Service) Connect(_ context.Context, peer prudp.Peer, payload []byte) (prudp.ConnectResult, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	key := peerKey(peer)
	digest := sha256.Sum256(payload)
	if previous := s.peers[key]; previous != nil {
		if previous.proof && !s.currentCredentials(previous) {
			return prudp.ConnectResult{}, errors.New("quazal: credentials changed")
		}
		if previous.handshake != digest {
			return prudp.ConnectResult{}, errors.New("quazal: conflicting repeated CONNECT")
		}
		return prudp.ConnectResult{Payload: append([]byte(nil), previous.connectReply...)}, nil
	}
	if len(s.peers) >= 4096 {
		return prudp.ConnectResult{}, errors.New("quazal: peer capacity reached")
	}
	state := &peerState{peer: peer, handshake: digest, cache: make(map[callID]cachedCall)}
	if s.options.Role == Auth {
		if len(payload) != 0 {
			return prudp.ConnectResult{}, errors.New("quazal: auth CONNECT must have an empty security payload")
		}
	} else {
		ticket, challenge, err := kerberos.OpenConnect(s.options.PrincipalKey, payload)
		if err != nil {
			return prudp.ConnectResult{}, err
		}
		request, err := kerberos.ParseConnectRequest(payload)
		if err != nil {
			return prudp.ConnectResult{}, err
		}
		book := s.options.Tickets
		book.mu.Lock()
		now := s.options.Now()
		s.purgeTicketsLocked(now)
		issued := book.issued[ticket.SessionKey]
		if issued == nil || issued.pid != ticket.PrincipalID || issued.destination != s.options.ServerPID || issued.digest != sha256.Sum256(request.Ticket) || issued.credentialVersion != book.versions[issued.pid] {
			book.mu.Unlock()
			return prudp.ConnectResult{}, errors.New("quazal: ticket was not issued by this runtime")
		}
		if old, seen := issued.nonces[challenge.Nonce]; seen && old != key {
			book.mu.Unlock()
			return prudp.ConnectResult{}, errors.New("quazal: replayed CONNECT challenge")
		}
		if len(issued.nonces) >= 64 {
			book.mu.Unlock()
			return prudp.ConnectResult{}, errors.New("quazal: ticket connection limit reached")
		}
		issued.nonces[challenge.Nonce] = key
		state.pid = ticket.PrincipalID
		state.guest = issued.guest
		state.proof = true
		state.credentialVersion = issued.credentialVersion
		book.mu.Unlock()
		state.connectReply = kerberos.ConnectReply(challenge.Nonce)
	}
	s.peers[key] = state
	if state.proof {
		s.options.Log.Info("ticket accepted", append(peer.LogFields(), "role", s.options.Role.String(), "pid", state.pid, "guest", state.guest)...)
	} else {
		s.options.Log.Debug("rendezvous connection opened", append(peer.LogFields(), "role", s.options.Role.String())...)
	}
	return prudp.ConnectResult{Payload: append([]byte(nil), state.connectReply...)}, nil
}

func (s *Service) Disconnect(peer prudp.Peer) {
	s.mu.Lock()
	s.disconnectLocked(peer, "transport disconnected")
	s.mu.Unlock()
}

func (s *Service) disconnectLocked(peer prudp.Peer, reason string) {
	if state := s.peers[peerKey(peer)]; state != nil {
		// The transport already logs every closed connection; only server-side retirements add a line.
		level := slog.LevelInfo
		if reason == "transport disconnected" {
			level = slog.LevelDebug
		}
		s.options.Log.Log(context.Background(), level, "session closed", append(peer.LogFields(), "role", s.options.Role.String(),
			"pid", state.pid, "cid", state.connectionID, "registered", state.registered, "reason", reason)...)
		if state.proof && state.registered && !state.guest && s.options.GameDisconnect != nil {
			s.options.GameDisconnect(peer, state.pid)
		}
	}
	delete(s.peers, peerKey(peer))
	out := s.outbound[:0]
	for _, message := range s.outbound {
		if peerKey(message.Peer) != peerKey(peer) {
			out = append(out, message)
		}
	}
	s.outbound = out
}

func (s *Service) Handle(_ context.Context, peer prudp.Peer, wire []byte) ([][]byte, error) {
	if len(wire) >= 5 && wire[4]&0x80 == 0 {
		return s.probeResponse(peer, wire)
	}
	request, err := rmc.ParseRequest(wire)
	if err != nil {
		return nil, err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	state := s.peers[peerKey(peer)]
	if state == nil {
		return nil, errors.New("quazal: RPC before CONNECT")
	}
	if state.proof && !s.currentCredentials(state) {
		return [][]byte{rmc.ErrorReply(request, rmc.GenericFailure)}, nil
	}
	id := callID{request.Protocol, request.CallID}
	digest := sha256.Sum256(wire)
	if old, exists := state.cache[id]; exists {
		if old.digest != digest {
			return [][]byte{rmc.ErrorReply(request, rmc.GenericFailure)}, nil
		}
		return [][]byte{append([]byte(nil), old.reply...)}, nil
	}
	payload, err := s.dispatch(peer, state, request)
	var reply []byte
	level, message := slog.LevelDebug, "rpc completed"
	if err != nil {
		reply = rmc.ErrorReply(request, rmc.GenericFailure)
		message = "rpc rejected"
		if !errors.As(err, new(loggedError)) {
			level = slog.LevelWarn
		}
	} else if reply, err = rmc.SuccessReply(request, payload); err != nil {
		return nil, err
	}
	// Build fields (and look up the account name) only when the line is kept.
	if s.options.Log.Enabled(context.Background(), level) {
		fields := append(peer.LogFields(), "role", s.options.Role.String(), "pid", state.pid, "cid", state.connectionID,
			"protocol", request.Protocol, "method", request.Method, "call_id", request.CallID)
		if message == "rpc rejected" {
			fields = append(fields, "reason", err.Error())
		}
		s.options.Log.Log(context.Background(), level, message, fields...)
	}
	if len(state.order) >= 128 {
		delete(state.cache, state.order[0])
		state.order = state.order[1:]
	}
	state.cache[id] = cachedCall{digest: digest, reply: append([]byte(nil), reply...)}
	state.order = append(state.order, id)
	return [][]byte{reply}, nil
}

func (s *Service) dispatch(peer prudp.Peer, state *peerState, request rmc.Request) ([]byte, error) {
	switch {
	case s.options.Role == Auth && request.Protocol == 10 && request.Method == 1:
		return s.login(state, request.Args)
	case s.options.Role == Auth && request.Protocol == 10 && request.Method == 3:
		return s.issueTicket(state, request.Args)
	case s.options.Role == Secure && request.Protocol == 11 && request.Method == 1:
		return s.register(peer, state, request.Args)
	case s.options.Role == Secure && request.Protocol == 11 && request.Method == 3:
		return s.connectionURLs(peer, state, request.Args)
	case s.options.Role == Secure && request.Protocol == 25 && request.Method == 1:
		return s.signup(state, request.Args)
	case s.options.Role == Secure && request.Protocol == 25 && request.Method == 4 && s.options.EnablePasswordChange:
		return s.changePassword(state, request.Args)
	case s.options.Role == Secure && request.Protocol == 25 && request.Method == 12:
		return s.updateContact(state, request.Args)
	case s.options.Role == Secure && request.Protocol == 25 && request.Method == 13:
		return s.updateAccountData(state, request.Args)
	case s.options.Role == Secure && request.Protocol == 25 && request.Method == 21:
		return s.signupWithData(state, request.Args)
	case s.options.Role == Secure && request.Protocol == 25 && request.Method == 17:
		return s.setStatus(peer, state, request.Args)
	case s.options.Role == Secure && request.Protocol == 3 && request.Method == 1:
		return s.requestProbes(peer, state, request.Args)
	default:
		if s.options.Role == Secure && s.options.GameRPC != nil {
			if !state.proof || !state.registered {
				return nil, errors.New("game RPC requires registered account proof")
			}
			if state.guest && (s.options.AllowGuestGameRPC == nil || !s.options.AllowGuestGameRPC(request)) {
				return nil, errors.New("game RPC requires registered account proof")
			}
			return s.options.GameRPC(peer, state.pid, request)
		}
		return nil, errors.New("unsupported protocol or method")
	}
}

func (s *Service) secureURL() string {
	return fmt.Sprintf("prudps:/address=%s;port=%d;stream=3;sid=1;PID=%d;CID=1;type=2", s.options.PublicIP, s.options.SecurePort, s.options.ServerPID)
}

func (s *Service) login(state *peerState, args []byte) ([]byte, error) {
	r := ddl.NewReader(args)
	name := r.String(max(15, len(s.options.Signup.Name)))
	if !r.Done() {
		return nil, ddl.ErrMalformed
	}
	guest := strings.EqualFold(name, s.options.Signup.Name)
	_, err := s.options.Names.Canonical(name)
	if !guest && err != nil {
		return nil, s.loginRejected(state, name, accounts.ErrAccountName)
	}
	pid := accounts.GuestPID
	key := s.guestKey
	if !guest {
		account, ok := s.options.Store.Lookup(name)
		if !ok {
			return nil, s.loginRejected(state, name, errors.New("account unavailable"))
		}
		pid = account.PID
		key = kerberos.ExtendInitial(account.InitialKey, pid)
	}
	validation := make([]byte, 16)
	if _, err := io.ReadFull(s.options.Random, validation); err != nil {
		return nil, fmt.Errorf("validation randomness unavailable: %w", err)
	}
	w := &ddl.Writer{}
	w.U32(rmc.Success)
	w.U32(pid)
	w.Buffer(kerberos.Seal(key, validation))
	w.String(s.secureURL())
	w.U32(0)
	w.String("")
	w.String("")
	reply, err := w.Bytes()
	if err != nil {
		return nil, err
	}
	state.pid = pid
	state.guest = guest
	s.options.Log.Info("login accepted", append(state.peer.LogFields(), "pid", pid, "guest", guest)...)
	return reply, nil
}

// loginRejected logs a refused login with the name as the client spelled it.
// A wrong password is not visible here: it fails later, at the secure CONNECT.
func (s *Service) loginRejected(state *peerState, name string, err error) error {
	s.options.Log.Info("login rejected", append(state.peer.LogFields(), "user", name, "reason", err.Error())...)
	return loggedError{err}
}

// accountCreated logs a 25/1 or 25/21 signup outcome; refusals carry the requested name.
func (s *Service) accountCreated(state *peerState, name string, account accounts.Account, err error) error {
	if err != nil {
		s.options.Log.Info("account refused", append(state.peer.LogFields(), "user", name, "reason", err.Error())...)
		return loggedError{err}
	}
	s.options.Log.Info("account created", append(state.peer.LogFields(), "pid", account.PID)...)
	return nil
}

func (s *Service) purgeTicketsLocked(now time.Time) {
	for key, issued := range s.options.Tickets.issued {
		if !now.Before(issued.expires) {
			delete(s.options.Tickets.issued, key)
		}
	}
}

func (s *Service) issueTicket(state *peerState, args []byte) ([]byte, error) {
	r := ddl.NewReader(args)
	source, destination := r.U32(), r.U32()
	if !r.Done() || state.pid == 0 || source != state.pid || destination != s.options.ServerPID {
		return nil, errors.New("ticket request is not bound to the selected account and service")
	}
	book := s.options.Tickets
	book.mu.Lock()
	defer book.mu.Unlock()
	clientKey := s.guestKey
	if !state.guest {
		account, found := s.options.Store.LookupPID(state.pid)
		if !found {
			return nil, errors.New("account unavailable")
		}
		clientKey = kerberos.ExtendInitial(account.InitialKey, account.PID)
	}
	s.purgeTicketsLocked(s.options.Now())
	held := 0
	for _, issued := range book.issued {
		if issued.title == s.options.Title {
			held++
		}
	}
	if held >= perTitleTickets {
		return nil, errors.New("ticket capacity reached")
	}
	var sessionKey kerberos.Key
	unique := false
	for tries := 0; tries < 4; tries++ {
		if _, err := io.ReadFull(s.options.Random, sessionKey[:]); err != nil {
			return nil, errors.New("session randomness unavailable")
		}
		if sessionKey != (kerberos.Key{}) && book.issued[sessionKey] == nil {
			unique = true
			break
		}
	}
	if !unique {
		return nil, errors.New("could not allocate a unique session key")
	}
	sealed, err := kerberos.IssueServiceTicket(clientKey, s.options.PrincipalKey, source, destination, sessionKey)
	if err != nil {
		return nil, err
	}
	envelope, err := kerberos.OpenServiceTicket(clientKey, sealed)
	if err != nil {
		return nil, err
	}
	book.issued[sessionKey] = &issuedTicket{title: s.options.Title, pid: source, destination: destination, guest: state.guest, digest: sha256.Sum256(envelope.Ticket), expires: s.options.Now().Add(s.options.TicketTTL), nonces: make(map[uint32]peerID), credentialVersion: book.versions[source]}
	w := &ddl.Writer{}
	w.U32(rmc.Success)
	w.Buffer(sealed)
	return w.Bytes()
}

func (s *Service) register(peer prudp.Peer, state *peerState, args []byte) ([]byte, error) {
	if !state.proof {
		return nil, errors.New("registration requires secure ticket proof")
	}
	r := ddl.NewReader(args)
	count := r.U32()
	if count > 32 {
		return nil, ddl.ErrMalformed
	}
	for n := uint32(0); n < count; n++ {
		url := r.String(512)
		if !strings.HasPrefix(url, "prudp:/") && !strings.HasPrefix(url, "prudps:/") {
			return nil, errors.New("invalid StationURL")
		}
	}
	if !r.Done() {
		return nil, ddl.ErrMalformed
	}
	if state.connectionID == 0 {
		// Connection IDs need only be unique among this service's live peers.
		used := make(map[uint32]bool, len(s.peers))
		for _, other := range s.peers {
			used[other.connectionID] = true
		}
		for id := uint32(1); id != 0; id++ {
			if !used[id] {
				state.connectionID = id
				break
			}
		}
		if state.connectionID == 0 {
			return nil, errors.New("connection ID space exhausted")
		}
	}
	if s.options.SingleRegistration && !state.guest {
		var previous []prudp.Peer
		for key, other := range s.peers {
			if key != peerKey(peer) && other.proof && other.registered && !other.guest && other.pid == state.pid {
				previous = append(previous, other.peer)
			}
		}
		if len(previous) > 128-len(s.outbound) {
			return nil, errors.New("registration retirement queue capacity reached")
		}
		for _, retired := range previous {
			s.disconnectLocked(retired, "replaced by fresh account registration")
			s.outbound = append(s.outbound, prudp.OutboundMessage{Peer: retired, Retire: true})
		}
	}
	state.registered = true
	s.options.Log.Debug("station registered", append(peer.LogFields(), "pid", state.pid, "cid", state.connectionID, "guest", state.guest)...)
	// This is the client's observed public StationURL. The scheme is title
	// policy: prudps selects the ticket-manager connection factory on clients.
	url := fmt.Sprintf("%s:/address=%s;port=%d;stream=3;sid=%d;PID=%d;CID=%d;type=2", s.options.RegisteredURLScheme, peer.Addr.Addr(), peer.Addr.Port(), peer.SourceStream&15, state.pid, state.connectionID)
	state.stationURL = url
	if !state.guest && s.options.GameRegistered != nil {
		s.options.GameRegistered(peer, state.pid, url)
	}
	w := &ddl.Writer{}
	w.U32(rmc.Success)
	w.U32(state.connectionID)
	w.String(url)
	return w.Bytes()
}

func (s *Service) signup(state *peerState, args []byte) ([]byte, error) {
	if !state.proof || !state.guest || !state.registered {
		return nil, errors.New("signup requires a registered guest connection")
	}
	r := ddl.NewReader(args)
	name, initial, contact, err := s.signupFields(r)
	if err != nil {
		return nil, err
	}
	if !r.Done() {
		return nil, errors.New("unsupported signup shape")
	}
	account, err := s.options.Store.CreateWithContact(name, initial, contact)
	if err := s.accountCreated(state, name, account, err); err != nil {
		return nil, err
	}
	w := &ddl.Writer{}
	w.U32(rmc.Success)
	return w.Bytes()
}

// signupFields reads the CreateAccount fields shared by 25/1 and 25/21:
// name, the 32-hex initial password hash, the title's signup parameter and
// contact, checked against the Signup policy.
func (s *Service) signupFields(r *ddl.Reader) (string, kerberos.Key, string, error) {
	name := r.String(15)
	text := r.String(32)
	parameter := r.U32()
	contact := r.String(255)
	var initial kerberos.Key
	if r.Err() != nil || parameter != s.options.Signup.Parameter || len(text) != 32 || strings.EqualFold(name, s.options.Signup.Name) {
		return "", initial, "", errors.New("unsupported signup shape")
	}
	raw, err := hex.DecodeString(text)
	if err != nil || len(raw) != 16 {
		return "", initial, "", errors.New("invalid initial hash")
	}
	if _, err := s.options.Names.Canonical(name); err != nil {
		return "", initial, "", accounts.ErrAccountName
	}
	copy(initial[:], raw)
	return name, initial, contact, nil
}
