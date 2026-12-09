package title

import (
	"errors"
	"fmt"
	"net/netip"
	"os"
	"strconv"

	"github.com/dead-game-entrepreneurs/quetzal/internal/game"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service/peerrelay"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

// Config is the configuration of a title whose bind, ports, payload wrapper
// and peer relay an operator selects with QUETZAL_<Env>_* variables
// (Commandos Strike Force and Project: Snowblind).
type Config struct {
	// Name is the title's display name in errors; Env its variable prefix.
	Name, Env            string
	Bind, PublicIP       netip.Addr
	AuthPort, SecurePort uint16
	StateDir             string
	// PayloadMode is "plain", "raw" or "rc4" (see Payload).
	PayloadMode                   string
	RelayMode                     string
	RelayFirstPort, RelayLastPort uint16
	// Accounts is the shared account store; nil opens the title's own.
	Accounts *accounts.Store
	// Storage holds the title's documents and keys; nil keeps them in
	// StateDir (see Tenant).
	Storage storage.Tenant
}

// Tenant returns the title's storage: Storage, or the StateDir directory.
func (c Config) Tenant() storage.Tenant {
	if c.Storage != nil {
		return c.Storage
	}
	return storage.Dir(c.StateDir)
}

// Load applies QUETZAL_<Env>_BIND, _PUBLIC_IP, _AUTH_PORT, _SECURE_PORT,
// _RELAY_FIRST_PORT, _RELAY_LAST_PORT, _PAYLOAD_MODE and _RELAY_MODE to the
// defaults in c and validates the result.
func (c Config) Load(bind string, publicIP netip.Addr, stateDir string) (Config, error) {
	c.PublicIP = publicIP
	c.StateDir = stateDir
	env := func(name string) string { return os.Getenv("QUETZAL_" + c.Env + "_" + name) }
	if value := env("BIND"); value != "" {
		bind = value
	}
	var err error
	c.Bind, err = netip.ParseAddr(bind)
	if err != nil {
		return c, fmt.Errorf("invalid %s bind: %w", c.Name, err)
	}
	if value := env("PUBLIC_IP"); value != "" {
		c.PublicIP, err = netip.ParseAddr(value)
		if err != nil {
			return c, fmt.Errorf("invalid %s public IP: %w", c.Name, err)
		}
	}
	for _, entry := range []struct {
		name string
		port *uint16
	}{{"AUTH_PORT", &c.AuthPort}, {"SECURE_PORT", &c.SecurePort}, {"RELAY_FIRST_PORT", &c.RelayFirstPort}, {"RELAY_LAST_PORT", &c.RelayLastPort}} {
		if value := env(entry.name); value != "" {
			n, e := strconv.ParseUint(value, 10, 16)
			if e != nil {
				return c, fmt.Errorf("invalid QUETZAL_%s_%s", c.Env, entry.name)
			}
			*entry.port = uint16(n)
		}
	}
	if value := env("PAYLOAD_MODE"); value != "" {
		c.PayloadMode = value
	}
	if value := env("RELAY_MODE"); value != "" {
		c.RelayMode = value
	}
	return c, c.Validate()
}

// Validate checks addresses, ports, the payload mode and the relay pool.
func (c Config) Validate() error {
	if !c.Bind.Is4() || c.Bind.IsMulticast() || c.Bind.String() == "255.255.255.255" {
		return fmt.Errorf("%s bind must be IPv4", c.Name)
	}
	if !c.PublicIP.Is4() || c.PublicIP.IsUnspecified() || c.PublicIP.IsMulticast() || c.PublicIP.String() == "255.255.255.255" {
		return fmt.Errorf("%s requires a usable public IPv4 address", c.Name)
	}
	if c.StateDir == "" && c.Storage == nil {
		return fmt.Errorf("%s state directory is required", c.Name)
	}
	if c.AuthPort != 0 && c.AuthPort == c.SecurePort {
		return fmt.Errorf("%s auth and secure ports overlap", c.Name)
	}
	switch c.PayloadMode {
	case "raw", "plain", "rc4":
	default:
		return fmt.Errorf("%s payload mode must be raw, plain or rc4", c.Name)
	}
	if err := c.Relay().Validate(); err != nil {
		return err
	}
	if c.RelayMode != "direct" {
		for _, port := range []uint16{c.AuthPort, c.SecurePort} {
			if port != 0 && port >= c.RelayFirstPort && port <= c.RelayLastPort {
				return errors.New(c.Name + " relay pool overlaps a backend port")
			}
		}
	}
	return nil
}

// Relay is the peer relay configuration: candidates are offered both in
// probes and in introductions.
func (c Config) Relay() peerrelay.Config {
	return peerrelay.Config{Mode: c.RelayMode, Bind: c.Bind, PublicIP: c.PublicIP, FirstPort: c.RelayFirstPort, LastPort: c.RelayLastPort, ProbeCandidates: true, IntroduceCandidates: true}
}

// RelayPool is the lazily bound UDP range the relay reserves, or nil in
// direct mode.
func (c Config) RelayPool() []game.PortRange {
	if c.RelayMode == "direct" {
		return nil
	}
	return []game.PortRange{{First: int(c.RelayFirstPort), Last: int(c.RelayLastPort)}}
}
