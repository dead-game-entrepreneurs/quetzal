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
	"github.com/dead-game-entrepreneurs/quetzal/internal/state"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

func main() {
	healthcheck := flag.Bool("healthcheck", false, "check the configured HTTP listener and exit")
	flag.Parse()
	log := slog.New(slog.NewJSONHandler(os.Stdout, nil))
	cfg, err := app.LoadConfig()
	if err != nil {
		log.Error("configuration", "err", err)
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
	defs, closeTenants, err := buildTenants(cfg, log)
	if err != nil {
		return err
	}
	defer closeTenants()
	return app.RunTenants(ctx, cfg, defs, log)
}

// titles registers every adapter. Only enabled ones load their settings.
// Each title also names the suffix its accounts take when another player
// already owns the name in the shared store, and how its saved data is
// re-keyed to shared PIDs (see openAccounts).
var titles = []struct {
	key    string
	suffix string
	remap  func(dir, backup string, old *accounts.Store, m accounts.Remap) error
	build  func(cfg app.Config, dir string, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error)
}{
	{"25tolife", "ttl", nil, func(cfg app.Config, dir string, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		relay, err := ttl25.LoadRelayConfig(cfg.Bind, cfg.PublicIP)
		if err != nil {
			return game.Definition{}, fmt.Errorf("relay: %w", err)
		}
		return ttl25.Definition(log, cfg.PublicIP, dir, key, store, relay)
	}},
	{"tdu", "tdu", func(dir, backup string, _ *accounts.Store, m accounts.Remap) error {
		return titledata.Remap(filepath.Join(backup, "title-data.json"), filepath.Join(dir, "title-data.json"), m)
	}, func(cfg app.Config, dir string, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		config, err := tdu.LoadConfig(cfg.Bind, cfg.PublicIP, dir)
		if err != nil {
			return game.Definition{}, fmt.Errorf("config: %w", err)
		}
		config.Accounts = store
		return tdu.Definition(log, config, key)
	}},
	{"wcc", "wcc", nil, func(cfg app.Config, dir string, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		return wcc.Definition(log, cfg.PublicIP, dir, key, store)
	}},
	{"commandos", "csf", nil, func(cfg app.Config, dir string, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		config, err := commandos.LoadConfig(cfg.Bind, cfg.PublicIP, dir)
		if err != nil {
			return game.Definition{}, fmt.Errorf("config: %w", err)
		}
		config.Accounts = store
		return commandos.Definition(log, config, key)
	}},
	{"snowblind", "psb", snowblind.Remap, func(cfg app.Config, dir string, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		config, err := snowblind.LoadConfig(cfg.Bind, cfg.PublicIP, dir)
		if err != nil {
			return game.Definition{}, fmt.Errorf("config: %w", err)
		}
		config.Accounts = store
		return snowblind.Definition(log, config, key)
	}},
	{"rsvpsp", "rsv", rsvpsp.Remap, func(cfg app.Config, dir string, log *slog.Logger, key kerberos.Key, store *accounts.Store) (game.Definition, error) {
		return rsvpsp.Definition(log, cfg.PublicIP, dir, key, store)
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

func buildTenants(cfg app.Config, log *slog.Logger) (defs []game.Definition, cleanup func(), err error) {
	var locks []*os.File
	cleanup = func() {
		for _, def := range defs {
			for _, service := range def.Auxiliary {
				if service != nil {
					_ = service.Close()
				}
			}
		}
		for i := len(locks) - 1; i >= 0; i-- {
			_ = locks[i].Close()
		}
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
	// The state root holds the shared account store (and 25 to Life's own
	// state); it is locked whether or not 25 to Life is enabled.
	rootLock, err := state.Lock(cfg.StateDir)
	if err != nil {
		return defs, cleanup, fmt.Errorf("state root: %w", err)
	}
	locks = append(locks, rootLock)
	store, err := openAccounts(cfg.StateDir, log)
	if err != nil {
		return defs, cleanup, err
	}
	for _, key := range keys {
		dir := tenantStateDir(cfg.StateDir, key)
		var principal kerberos.Key
		var openErr error
		if dir == cfg.StateDir {
			principal, openErr = state.PrincipalKey(dir)
		} else {
			var lock *os.File
			lock, principal, openErr = app.OpenState(dir)
			if openErr == nil {
				locks = append(locks, lock)
			}
		}
		if openErr != nil {
			return defs, cleanup, fmt.Errorf("tenant %s state: %w", key, openErr)
		}
		tenantLog := log.With("tenant", key, "game", key)
		def, err := titles[titleIndex(key)].build(cfg, dir, tenantLog, principal, store)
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
