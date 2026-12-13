package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"github.com/dead-game-entrepreneurs/quetzal/internal/app"
	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/commandos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/rsvpsp"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/snowblind"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/tdu"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/tdu/titledata"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/ttl25"
	"github.com/dead-game-entrepreneurs/quetzal/internal/games/wcc"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "check the configured HTTP listener and exit")
	importDir := flag.Bool("import-state", false, "import QUETZAL_STATE_DIR into the empty QUETZAL_DATABASE_URL database and exit")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := app.LoadConfig()
	if err != nil {
		log.Error("configuration invalid", "err", err)
		os.Exit(2)
	}
	log = slog.New(slog.NewJSONHandler(os.Stdout, &slog.HandlerOptions{Level: cfg.LogLevel}))
	if *healthcheck {
		client := http.Client{Timeout: 3 * time.Second}
		response, err := client.Get("http://" + cfg.HTTPAddress() + "/healthz")
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		response.Body.Close()
		if response.StatusCode != http.StatusOK {
			os.Exit(1)
		}
		return
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if *importDir {
		if cfg.DatabaseURL == "" {
			log.Error("import failed", "err", "QUETZAL_DATABASE_URL is required")
			os.Exit(2)
		}
		if err := importState(ctx, cfg, log); err != nil {
			log.Error("import failed", "err", err)
			os.Exit(1)
		}
		return
	}
	if err := runServer(ctx, cfg, log); err != nil && !errors.Is(err, context.Canceled) {
		log.Error("exiting", "err", err)
		os.Exit(1)
	}
	log.Info("stopped")
}

// Tenant state is isolated even though transport/auth code is shared. The first
// adapter retains its existing location so enabling a new game does not rename
// or hide working accounts, community data or its principal key.
func tenantStateDir(root, key string) string {
	if key == "25tolife" {
		return root
	}
	return filepath.Join(root, "tenants", key)
}

func runServer(ctx context.Context, cfg app.Config, log *slog.Logger) error {
	// Losing the database session that holds the state locks stops the
	// server: another instance may already own them.
	ctx, cancel := context.WithCancelCause(ctx)
	defer cancel(nil)
	defs, closeTenants, err := startTenants(ctx, cfg, log, cancel)
	if err != nil {
		return err
	}
	defer closeTenants()
	err = app.RunTenants(ctx, cfg, defs, log)
	if cause := context.Cause(ctx); cause != nil && !errors.Is(cause, context.Canceled) {
		return cause
	}
	return err
}

// titles registers every adapter. Only enabled ones load their settings.
// Each title also names the suffix an account takes when another of its
// accounts already joined the shared account of that name, and how its saved
// data is re-keyed to shared PIDs (see openAccounts).
var titles = []struct {
	key    string
	suffix string
	remap  func(dir, backup string, old *accounts.Store, m accounts.Remap) error
	build  func(cfg app.Config, dir string, st storage.Tenant, news storage.News, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error)
}{
	{"25tolife", "ttl", nil, func(cfg app.Config, dir string, st storage.Tenant, news storage.News, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		relay, err := ttl25.LoadRelayConfig(cfg.Bind, cfg.PublicIP)
		if err != nil {
			return game.Definition{}, fmt.Errorf("relay: %w", err)
		}
		return ttl25.Definition(log, cfg.PublicIP, st, key, store, news, relay)
	}},
	{"tdu", "tdu", func(dir, backup string, _ *accounts.Store, m accounts.Remap) error {
		return titledata.Remap(storage.File(filepath.Join(backup, "title-data.json")), storage.File(filepath.Join(dir, "title-data.json")), m)
	}, func(cfg app.Config, dir string, st storage.Tenant, news storage.News, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		config, err := tdu.LoadConfig(cfg.Bind, cfg.PublicIP, dir)
		if err != nil {
			return game.Definition{}, fmt.Errorf("config: %w", err)
		}
		config.Accounts, config.Storage = store, st
		return tdu.Definition(log, config, key)
	}},
	{"wcc", "wcc", nil, func(cfg app.Config, dir string, st storage.Tenant, news storage.News, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		return wcc.Definition(log, cfg.PublicIP, st, key, store)
	}},
	{"commandos", "csf", nil, func(cfg app.Config, dir string, st storage.Tenant, news storage.News, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		config, err := commandos.LoadConfig(cfg.Bind, cfg.PublicIP, dir)
		if err != nil {
			return game.Definition{}, fmt.Errorf("config: %w", err)
		}
		config.Accounts, config.Storage = store, st
		return commandos.Definition(log, config, key)
	}},
	{"snowblind", "psb", snowblind.Remap, func(cfg app.Config, dir string, st storage.Tenant, news storage.News, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		config, err := snowblind.LoadConfig(cfg.Bind, cfg.PublicIP, dir)
		if err != nil {
			return game.Definition{}, fmt.Errorf("config: %w", err)
		}
		config.Accounts, config.Storage = store, st
		return snowblind.Definition(log, config, key)
	}},
	{"rsvpsp", "rsv", rsvpsp.Remap, func(cfg app.Config, dir string, st storage.Tenant, news storage.News, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		return rsvpsp.Definition(log, cfg.PublicIP, st, key, store)
	}},
}

func titleIndex(key string) int {
	for i, t := range titles {
		if t.key == key {
			return i
		}
	}
	return -1
}

func buildTenants(cfg app.Config, log *slog.Logger) ([]game.Definition, func(), error) {
	return startTenants(context.Background(), cfg, log, nil)
}

// startTenants opens the state backend (ctx bounds waiting for it) and
// builds every enabled tenant. lost, if set, is called when the database
// session holding the state locks is gone.
func startTenants(ctx context.Context, cfg app.Config, log *slog.Logger, lost func(error)) (defs []game.Definition, cleanup func(), err error) {
	var releases []func()
	closeBackend := func() {}
	cleanup = func() {
		for _, def := range defs {
			for _, service := range def.Auxiliary {
				if service != nil {
					_ = service.Close()
				}
			}
		}
		for i := len(releases) - 1; i >= 0; i-- {
			releases[i]()
		}
		closeBackend()
	}
	failed := true
	defer func() {
		if failed {
			cleanup()
		}
	}()
	keys := cfg.Games
	if len(keys) == 0 {
		keys = []string{"25tolife"}
	}
	// Reject unknown adapters before creating any state.
	seen := map[string]bool{}
	for _, key := range keys {
		if titleIndex(key) < 0 {
			names := make([]string, len(titles))
			for i, t := range titles {
				names[i] = t.key
			}
			return nil, cleanup, fmt.Errorf("unknown game %q; available: %s", key, strings.Join(names, ","))
		}
		if seen[key] {
			return nil, cleanup, fmt.Errorf("duplicate game %q", key)
		}
		seen[key] = true
	}
	backend, err := openBackend(ctx, cfg, lost)
	if err != nil {
		return defs, cleanup, fmt.Errorf("storage: %w", err)
	}
	closeBackend = backend.close
	if d, ok := backend.(database); ok {
		if err := refuseEmptyOverState(ctx, d.db, cfg.StateDir); err != nil {
			return defs, cleanup, err
		}
	}
	store, releaseAccounts, err := backend.accounts(log)
	if err != nil {
		return defs, cleanup, err
	}
	releases = append(releases, releaseAccounts)
	log = slog.New(app.WithUsers(log.Handler(), store))
	for _, key := range keys {
		release, err := backend.lock(key)
		if err != nil {
			return defs, cleanup, fmt.Errorf("tenant %s state: %w", key, err)
		}
		releases = append(releases, release)
		st := backend.tenant(key)
		principal, err := st.Key("principal")
		if err != nil {
			return defs, cleanup, fmt.Errorf("tenant %s state: %w", key, err)
		}
		tenantLog := log.With("game", key)
		def, err := titles[titleIndex(key)].build(cfg, tenantStateDir(cfg.StateDir, key), st, backend.news(key), tenantLog, principal, store)
		if err != nil {
			return defs, cleanup, fmt.Errorf("tenant %s: %w", key, err)
		}
		defs = append(defs, def)
	}
	if err = app.ValidateTenants(cfg, defs); err != nil {
		return defs, cleanup, err
	}
	failed = false
	return defs, cleanup, nil
}
