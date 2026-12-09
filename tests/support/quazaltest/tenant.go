package quazaltest

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/netip"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"github.com/princebyyourlogic/quetzal/internal/game"
	"github.com/princebyyourlogic/quetzal/internal/protocol/quazal"
	"github.com/princebyyourlogic/quetzal/internal/quazalcrypto"
)

// Loopback is the bind and public address used by tenant tests.
var Loopback = netip.MustParseAddr("127.0.0.1")

// Key is a fixed nonzero principal key for tests.
func Key() quazalcrypto.Key {
	var key quazalcrypto.Key
	key[0] = 42
	return key
}

// Accounts creates named accounts in a tenant's accounts.json before the
// tenant opens it. Each password is also the account's name + " password".
func Accounts(t testing.TB, stateDir string, names ...string) {
	t.Helper()
	if err := os.MkdirAll(stateDir, 0o700); err != nil {
		t.Fatal(err)
	}
	store, err := quazal.OpenStore(filepath.Join(stateDir, "accounts.json"))
	if err != nil {
		t.Fatal(err)
	}
	for _, name := range names {
		if _, err := store.Create(name, quazalcrypto.InitialKey([]byte(Password(name)))); err != nil {
			t.Fatal(err)
		}
	}
}

// Password is the test password of an account created by Accounts.
func Password(name string) string { return name + " password" }

// Start binds a definition's UDP ports on loopback (port 0 binds an
// ephemeral port), builds its services, serves them and returns the bound
// addresses in UDPPorts order. Everything stops when the test ends.
func Start(t testing.TB, def game.Definition) []netip.AddrPort {
	t.Helper()
	var sockets []*net.UDPConn
	var addresses []netip.AddrPort
	for _, port := range def.UDPPorts {
		conn, err := net.ListenUDP("udp4", net.UDPAddrFromAddrPort(netip.AddrPortFrom(Loopback, uint16(port))))
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = conn.Close() })
		sockets = append(sockets, conn)
		addresses = append(addresses, conn.LocalAddr().(*net.UDPAddr).AddrPort())
	}
	var services []game.UDPService
	if def.NewServices != nil {
		built, err := def.NewServices(sockets, nil)
		if err != nil {
			t.Fatal(err)
		}
		services = built
	} else {
		for _, conn := range sockets {
			service, err := def.NewUDP(conn, nil)
			if err != nil {
				t.Fatal(err)
			}
			services = append(services, service)
		}
	}
	services = append(services, def.Auxiliary...)
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, len(services))
	for _, service := range services {
		go func() { done <- service.Serve(ctx) }()
	}
	t.Cleanup(func() {
		cancel()
		for _, service := range services {
			_ = service.Close()
		}
		for range services {
			select {
			case <-done:
			case <-time.After(3 * time.Second):
				t.Error("service failed to stop")
			}
		}
	})
	return addresses
}

// Logs captures structured log records so tests can read why a call was
// refused without depending on log formatting.
type Logs struct {
	mu      sync.Mutex
	records []map[string]any
}

// Logger returns a logger that records into l.
func (l *Logs) Logger() *slog.Logger { return slog.New(&logHandler{logs: l}) }

// Find returns the last record with this message whose attributes match.
func (l *Logs) Find(message string, match map[string]any) (map[string]any, bool) {
	l.mu.Lock()
	defer l.mu.Unlock()
	for i := len(l.records) - 1; i >= 0; i-- {
		record := l.records[i]
		if record["msg"] != message {
			continue
		}
		ok := true
		for key, value := range match {
			if record[key] != value {
				ok = false
				break
			}
		}
		if ok {
			return record, true
		}
	}
	return nil, false
}

type logHandler struct {
	logs  *Logs
	attrs []slog.Attr
}

func (h *logHandler) Enabled(context.Context, slog.Level) bool { return true }
func (h *logHandler) Handle(_ context.Context, r slog.Record) error {
	record := map[string]any{"msg": r.Message, "level": r.Level.String()}
	add := func(a slog.Attr) bool {
		record[a.Key] = a.Value.Resolve().Any()
		return true
	}
	for _, a := range h.attrs {
		add(a)
	}
	r.Attrs(add)
	h.logs.mu.Lock()
	h.logs.records = append(h.logs.records, record)
	if len(h.logs.records) > 100000 {
		h.logs.records = h.logs.records[50000:]
	}
	h.logs.mu.Unlock()
	return nil
}
func (h *logHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &logHandler{logs: h.logs, attrs: append(append([]slog.Attr(nil), h.attrs...), attrs...)}
}
func (h *logHandler) WithGroup(string) slog.Handler { return h }

// Discard is a logger that drops everything.
func Discard() *slog.Logger { return slog.New(slog.NewTextHandler(io.Discard, nil)) }
