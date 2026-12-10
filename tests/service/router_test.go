package service_test

import (
	"bytes"
	"errors"
	"testing"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service/health"
	"github.com/dead-game-entrepreneurs/quetzal/tests/support/quazaltest"
)

func reply(b ...byte) service.Handler {
	return func(prudp.Peer, uint32, rmc.Request) ([]byte, error) { return b, nil }
}

func TestRouterPrefersMethodRoutesOverProtocolRoutes(t *testing.T) {
	logs := &quazaltest.Logs{}
	r := service.NewRouter("example", logs.Logger())
	r.Protocol(21, reply(1))
	r.Method(21, 7, reply(2))
	r.Methods(50, []uint32{1, 2}, reply(3))
	for _, test := range []struct {
		protocol byte
		method   uint32
		want     byte
	}{{21, 1, 1}, {21, 7, 2}, {50, 1, 3}, {50, 2, 3}} {
		got, err := r.Serve(prudp.Peer{}, 1000, rmc.Request{Protocol: test.protocol, Method: test.method})
		if err != nil || !bytes.Equal(got, []byte{test.want}) {
			t.Fatalf("%d/%d -> %v %v", test.protocol, test.method, got, err)
		}
	}
	if _, ok := logs.Find("unsupported rpc", map[string]any{"service": "example"}); ok {
		t.Fatal("routed calls were logged as unsupported")
	}
}

func TestRouterRefusesAndLogsOnlyMetadata(t *testing.T) {
	logs := &quazaltest.Logs{}
	r := service.NewRouter("example", logs.Logger())
	r.Method(21, 1, func(prudp.Peer, uint32, rmc.Request) ([]byte, error) {
		return nil, service.Unsupported("unsupported example method")
	})
	secret := []byte("synthetic password hash")
	for _, request := range []rmc.Request{{Protocol: 60, Method: 3, Args: secret}, {Protocol: 21, Method: 1, Args: secret}} {
		_, err := r.Serve(prudp.Peer{}, 1001, request)
		if !errors.Is(err, service.ErrUnsupported) {
			t.Fatalf("%d/%d error %v", request.Protocol, request.Method, err)
		}
		record, ok := logs.Find("unsupported rpc", map[string]any{"service": "example", "protocol": uint64(request.Protocol), "method": uint64(request.Method)})
		if !ok || record["bytes"] != int64(len(secret)) || record["pid"] != uint64(1001) {
			t.Fatalf("refusal log %v", record)
		}
		// Only these fields: anything else could carry the arguments.
		allowed := map[string]bool{"msg": true, "level": true, "conn": true, "ip": true, "port": true, "local_port": true, "service": true, "protocol": true, "method": true, "pid": true, "bytes": true}
		for key := range record {
			if !allowed[key] {
				t.Fatalf("refusal log has field %q", key)
			}
		}
		if len(record) != len(allowed) {
			t.Fatalf("refusal log fields %v", record)
		}
	}
	if _, err := r.Serve(prudp.Peer{}, 1001, rmc.Request{Protocol: 21, Method: 1}); err.Error() != "unsupported example method" {
		t.Fatalf("handler text not kept: %v", err)
	}
}

func TestRouterOtherErrorsAreNotRefusals(t *testing.T) {
	logs := &quazaltest.Logs{}
	r := service.NewRouter("example", logs.Logger())
	failure := errors.New("malformed")
	r.Protocol(21, func(prudp.Peer, uint32, rmc.Request) ([]byte, error) { return nil, failure })
	if _, err := r.Serve(prudp.Peer{}, 1000, rmc.Request{Protocol: 21, Method: 1}); err != failure {
		t.Fatalf("error %v", err)
	}
	if _, ok := logs.Find("unsupported rpc", map[string]any{"service": "example"}); ok {
		t.Fatal("handler failure logged as unsupported")
	}
}

func TestGuestAllowListIsPerMethod(t *testing.T) {
	r := service.NewRouter("example", quazaltest.Discard())
	health.Register(r)
	for _, test := range []struct {
		protocol byte
		method   uint32
		want     bool
	}{{18, 1, true}, {19, 1, true}, {18, 2, false}, {21, 1, false}} {
		if got := r.AllowsGuest(rmc.Request{Protocol: test.protocol, Method: test.method}); got != test.want {
			t.Fatalf("%d/%d guest %v", test.protocol, test.method, got)
		}
	}
}

func TestHealthPingsReplyTrueAndRejectArguments(t *testing.T) {
	r := service.NewRouter("example", quazaltest.Discard())
	health.Register(r)
	for _, protocol := range []byte{health.Health, health.Monitoring} {
		got, err := r.Serve(prudp.Peer{}, 100, rmc.Request{Protocol: protocol, Method: 1})
		if err != nil || !bytes.Equal(got, []byte{1}) {
			t.Fatalf("ping %d: %v %v", protocol, got, err)
		}
		if _, err := r.Serve(prudp.Peer{}, 100, rmc.Request{Protocol: protocol, Method: 1, Args: []byte{0}}); !errors.Is(err, rmc.ErrMalformed) {
			t.Fatalf("ping %d with arguments: %v", protocol, err)
		}
	}
}
