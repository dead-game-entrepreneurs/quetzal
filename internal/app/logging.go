package app

import (
	"context"
	"log/slog"
)

// AccountNames resolves a shared player ID to its account name.
type AccountNames interface {
	NameOf(pid uint32) (string, bool)
}

// WithUsers adds a `user` field (the account name) to every record that carries
// a `pid` field, so one player's session can be filtered by name (docs/logging.md).
func WithUsers(next slog.Handler, names AccountNames) slog.Handler {
	if names == nil {
		return next
	}
	return &userHandler{next: next, names: names}
}

type userHandler struct {
	next  slog.Handler
	names AccountNames
	// named is set once a With call attached pid (and so user) to next.
	named bool
}

func (h *userHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return h.next.Enabled(ctx, level)
}

func (h *userHandler) Handle(ctx context.Context, r slog.Record) error {
	if !h.named {
		var user string
		r.Attrs(func(a slog.Attr) bool {
			if a.Key == "pid" {
				user = h.lookup(a.Value)
				return false
			}
			return true
		})
		if user != "" {
			r.AddAttrs(slog.String("user", user))
		}
	}
	return h.next.Handle(ctx, r)
}

func (h *userHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	named := h.named
	for _, a := range attrs {
		if a.Key == "pid" && !named {
			named = true
			if user := h.lookup(a.Value); user != "" {
				attrs = append(attrs[:len(attrs):len(attrs)], slog.String("user", user))
			}
		}
	}
	return &userHandler{next: h.next.WithAttrs(attrs), names: h.names, named: named}
}

// WithGroup nests later attributes, which a top-level pid lookup no longer sees.
func (h *userHandler) WithGroup(name string) slog.Handler {
	return &userHandler{next: h.next.WithGroup(name), names: h.names, named: true}
}

func (h *userHandler) lookup(v slog.Value) string {
	v = v.Resolve()
	var pid uint64
	switch v.Kind() {
	case slog.KindUint64:
		pid = v.Uint64()
	case slog.KindInt64:
		if v.Int64() < 0 {
			return ""
		}
		pid = uint64(v.Int64())
	default:
		return ""
	}
	if pid == 0 || pid > 0xffffffff {
		return ""
	}
	name, ok := h.names.NameOf(uint32(pid))
	if !ok {
		return ""
	}
	return name
}
