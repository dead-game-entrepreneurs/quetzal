package snowblind

import (
	"net/netip"

	"github.com/dead-game-entrepreneurs/quetzal/internal/title"
)

// Config is the operator configuration (QUETZAL_SNOWBLIND_*).
type Config = title.Config

// DefaultConfig uses the retail ports. The stock US guest-login capture uses
// the plain compression wrapper.
func DefaultConfig() Config {
	return Config{Name: "Snowblind", Env: "SNOWBLIND", AuthPort: 13015, SecurePort: 13016, PayloadMode: "plain", RelayMode: "adaptive", RelayFirstPort: 30800, RelayLastPort: 30927}
}

func LoadConfig(bind string, publicIP netip.Addr, stateDir string) (Config, error) {
	return DefaultConfig().Load(bind, publicIP, stateDir)
}
