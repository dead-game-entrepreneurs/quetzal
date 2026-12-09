// Package quazaltest drives a Quetzal tenant over real loopback UDP the way a
// stock client does: PRUDP handshakes, payload wrappers, RMC calls, Kerberos
// tickets and secure CONNECT proofs. It uses only the exported protocol
// packages, so black-box tests stay valid while the server's internals move.
package quazaltest

import (
	"bytes"
	"crypto/rc4"
	"net"
	"net/netip"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
)

// Transport is a title's client-side PRUDP dialect.
type Transport struct {
	// Seed is the checksum seed (the access key's byte sum).
	Seed byte
	// Payload is "plain" (selector-0 wrapper), "rc4" (the wrapper under the
	// default "CD&ML" RC4 key) or "raw" (no wrapper).
	Payload string
	// ImplicitSize omits the DATA size field, as older SDK clients do.
	ImplicitSize bool
}

// GuestName and GuestPassword are the SDK's built-in guest principal.
const (
	GuestName     = "guest"
	GuestPassword = "h7fyctiuucf"
)

var callBase atomic.Uint32

// Client is one PRUDP connection to one endpoint.
type Client struct {
	t        testing.TB
	conn     *net.UDPConn
	tr       Transport
	cookie   uint32
	sequence uint16
	call     uint32
	// received holds the reliable sequence numbers already delivered, so
	// resends acknowledged late are not read as the next reply.
	received map[uint16]bool
	// ServerCalls collects server-initiated requests seen while waiting for
	// replies. Each was acknowledged and answered with an empty success.
	ServerCalls []rmc.Request
}

// Addr is the client's local UDP address.
func (c *Client) Addr() netip.AddrPort { return c.conn.LocalAddr().(*net.UDPAddr).AddrPort() }

// CallID is the ID of the most recent call.
func (c *Client) CallID() uint32 { return c.call }

func (c *Client) wrap(b []byte) []byte {
	if len(b) == 0 || c.tr.Payload == "raw" {
		return bytes.Clone(b)
	}
	out := append([]byte{0}, b...)
	if c.tr.Payload == "rc4" {
		cipher, _ := rc4.NewCipher([]byte("CD&ML"))
		cipher.XORKeyStream(out, out)
	}
	return out
}

func (c *Client) unwrap(b []byte) []byte {
	c.t.Helper()
	if len(b) == 0 || c.tr.Payload == "raw" {
		return bytes.Clone(b)
	}
	out := bytes.Clone(b)
	if c.tr.Payload == "rc4" {
		cipher, _ := rc4.NewCipher([]byte("CD&ML"))
		cipher.XORKeyStream(out, out)
	}
	if out[0] != 0 {
		c.t.Fatalf("server used compression selector %d", out[0])
	}
	return out[1:]
}

func (c *Client) send(p prudp.Packet) {
	c.t.Helper()
	p.Source, p.Destination = 0x3f, 0x31
	if p.Type != prudp.SYN {
		p.Signature, p.Session = c.cookie, 0x27
	}
	wire, err := p.Marshal(c.tr.Seed)
	if err != nil {
		c.t.Fatal(err)
	}
	if _, err := c.conn.Write(wire); err != nil {
		c.t.Fatal(err)
	}
}

func (c *Client) read(timeout time.Duration) (prudp.Packet, bool) {
	c.t.Helper()
	_ = c.conn.SetReadDeadline(time.Now().Add(timeout))
	wire := make([]byte, 65535)
	n, err := c.conn.Read(wire)
	if err != nil {
		return prudp.Packet{}, false
	}
	p, used, err := prudp.ParseFrame(wire[:n], c.tr.Seed)
	if err != nil || used != n {
		c.t.Fatalf("server frame did not parse with seed %#x: %x %v", c.tr.Seed, wire[:n], err)
	}
	return p, true
}

// Dial completes SYN and CONNECT with an optional secure CONNECT payload and
// returns the client and the unwrapped CONNECT reply payload.
func Dial(t testing.TB, addr netip.AddrPort, tr Transport, security []byte) (*Client, []byte) {
	t.Helper()
	conn, err := net.DialUDP("udp4", nil, net.UDPAddrFromAddrPort(addr))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	c := &Client{t: t, conn: conn, tr: tr, sequence: 2, call: callBase.Add(1) * 100000, received: map[uint16]bool{}}
	c.send(prudp.Packet{Type: prudp.SYN, Flags: prudp.FlagNeedsAck})
	syn, ok := c.read(2 * time.Second)
	if !ok || syn.Type != prudp.SYN || syn.Flags&prudp.FlagAck == 0 {
		t.Fatalf("SYN reply %+v", syn)
	}
	c.cookie = syn.ConnectionSignature
	c.send(prudp.Packet{Type: prudp.CONNECT, Flags: prudp.FlagReliable | prudp.FlagNeedsAck, Sequence: 1, ConnectionSignature: 0x12345678, Payload: c.wrap(security)})
	ack, ok := c.read(2 * time.Second)
	if !ok || ack.Type != prudp.CONNECT || ack.Flags&prudp.FlagAck == 0 {
		t.Fatalf("CONNECT reply %+v", ack)
	}
	return c, c.unwrap(ack.Payload)
}

// Call sends one RMC request and returns its reply. Server-initiated
// requests that arrive first are answered and kept in ServerCalls.
func (c *Client) Call(protocol byte, method uint32, args []byte) rmc.Response {
	c.t.Helper()
	reply, ok := c.TryCall(protocol, method, args)
	if !ok {
		c.t.Fatalf("no reply to %d/%d", protocol, method)
	}
	return reply
}

// TryCall is Call that reports a missing reply (a closed connection, say)
// instead of failing the test.
func (c *Client) TryCall(protocol byte, method uint32, args []byte) (rmc.Response, bool) {
	c.t.Helper()
	c.call++
	wire, err := rmc.EncodeRequest(rmc.Request{Protocol: protocol, Method: method, CallID: c.call, Args: args})
	if err != nil {
		c.t.Fatal(err)
	}
	flags := prudp.FlagReliable | prudp.FlagNeedsAck
	if !c.tr.ImplicitSize {
		flags |= prudp.FlagSize
	}
	c.send(prudp.Packet{Type: prudp.DATA, Flags: flags, Sequence: c.sequence, Payload: c.wrap(wire)})
	c.sequence++
	var message []byte
	for range 64 {
		p, ok := c.read(2 * time.Second)
		if !ok {
			break
		}
		if p.Flags&prudp.FlagAck != 0 || p.Type == prudp.PING {
			continue
		}
		if p.Type != prudp.DATA {
			c.t.Fatalf("unexpected packet %+v", p)
		}
		// The ACK must echo the fragment ID or the server keeps resending.
		c.send(prudp.Packet{Type: prudp.DATA, Flags: prudp.FlagAck, Sequence: p.Sequence, Fragment: p.Fragment})
		if c.received[p.Sequence] {
			continue // a resend of DATA already delivered
		}
		c.received[p.Sequence] = true
		message = append(message, c.unwrap(p.Payload)...)
		if p.Fragment != 0 {
			continue
		}
		whole := message
		message = nil
		if len(whole) >= 5 && whole[4]&0x80 != 0 {
			c.answer(whole)
			continue
		}
		reply, err := rmc.ParseResponse(whole)
		if err != nil {
			c.t.Fatal(err)
		}
		// Failure replies carry no method.
		if reply.Protocol != protocol || reply.CallID != c.call || reply.Success && reply.Method != method {
			c.t.Fatalf("mismatched reply %+v to %d/%d", reply, protocol, method)
		}
		return reply, true
	}
	return rmc.Response{}, false
}

func (c *Client) answer(wire []byte) {
	c.t.Helper()
	request, err := rmc.ParseRequest(wire)
	if err != nil {
		c.t.Fatal(err)
	}
	c.ServerCalls = append(c.ServerCalls, request)
	reply, err := rmc.SuccessReply(request, nil)
	if err != nil {
		c.t.Fatal(err)
	}
	flags := prudp.FlagReliable | prudp.FlagNeedsAck
	if !c.tr.ImplicitSize {
		flags |= prudp.FlagSize
	}
	c.send(prudp.Packet{Type: prudp.DATA, Flags: flags, Sequence: c.sequence, Payload: c.wrap(reply)})
	c.sequence++
}

// OK calls and fails the test unless the call succeeded.
func (c *Client) OK(protocol byte, method uint32, args []byte) []byte {
	c.t.Helper()
	reply := c.Call(protocol, method, args)
	if !reply.Success {
		c.t.Fatalf("RPC %d/%d failed: %#x", protocol, method, reply.ErrorCode)
	}
	return reply.Payload
}

// Args builds an argument buffer with the DDL writer.
func Args(t testing.TB, fill func(*ddl.Writer)) []byte {
	t.Helper()
	var w ddl.Writer
	fill(&w)
	b, err := w.Bytes()
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// Login is TicketGranting 10/1 and 10/3 on the auth endpoint. It checks the
// password proof and returns the PID, the opened ticket and the secure URL.
func Login(t testing.TB, auth netip.AddrPort, tr Transport, name, password string) (uint32, kerberos.ServiceTicketEnvelope, string) {
	t.Helper()
	c, _ := Dial(t, auth, tr, nil)
	r := ddl.NewReader(c.OK(10, 1, Args(t, func(w *ddl.Writer) { w.String(name) })))
	if r.U32() != rmc.Success {
		t.Fatal("login result")
	}
	pid := r.U32()
	proof := r.Buffer(128)
	url := r.String(512)
	if r.U32() != 0 || r.String(512) != "" || r.String(255) != "" || !r.Done() {
		t.Fatal("login reply shape")
	}
	key := kerberos.PasswordKey([]byte(password), pid)
	if _, err := kerberos.Open(key, proof); err != nil {
		t.Fatalf("login proof: %v", err)
	}
	r = ddl.NewReader(c.OK(10, 3, Args(t, func(w *ddl.Writer) { w.U32(pid); w.U32(2) })))
	if r.U32() != rmc.Success {
		t.Fatal("ticket result")
	}
	sealed := r.Buffer(1024)
	if !r.Done() {
		t.Fatal("ticket reply shape")
	}
	ticket, err := kerberos.OpenServiceTicket(key, sealed)
	if err != nil {
		t.Fatal(err)
	}
	return pid, ticket, url
}

// Secure connects to the secure endpoint with a ticket proof.
func Secure(t testing.TB, secure netip.AddrPort, tr Transport, pid uint32, ticket kerberos.ServiceTicketEnvelope, nonce uint32) *Client {
	t.Helper()
	b, err := kerberos.BuildConnect(ticket.Ticket, ticket.SessionKey, kerberos.Challenge{PrincipalID: pid, Nonce: nonce})
	if err != nil {
		t.Fatal(err)
	}
	c, reply := Dial(t, secure, tr, b)
	if err := kerberos.VerifyConnectReply(reply, nonce); err != nil {
		t.Fatal(err)
	}
	return c
}

// Register is SecureConnection 11/1 with no client URLs. It returns the
// connection ID and the server-observed StationURL.
func (c *Client) Register() (uint32, string) {
	c.t.Helper()
	r := ddl.NewReader(c.OK(11, 1, Args(c.t, func(w *ddl.Writer) { w.U32(0) })))
	if r.U32() != rmc.Success {
		c.t.Fatal("registration result")
	}
	cid := r.U32()
	url := r.String(512)
	if cid == 0 || !r.Done() || !strings.Contains(url, ":/address=") {
		c.t.Fatalf("registration reply cid=%d url=%q", cid, url)
	}
	return cid, url
}

// Player logs in, connects to the secure endpoint and registers.
func Player(t testing.TB, endpoints [2]netip.AddrPort, tr Transport, name, password string, nonce uint32) (*Client, uint32) {
	t.Helper()
	pid, ticket, _ := Login(t, endpoints[0], tr, name, password)
	c := Secure(t, endpoints[1], tr, pid, ticket, nonce)
	c.Register()
	return c, pid
}
