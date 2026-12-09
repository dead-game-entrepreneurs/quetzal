package commandos

import (
	"net/netip"

	"github.com/dead-game-entrepreneurs/quetzal/internal/title"
)

// Config is the operator configuration (QUETZAL_COMMANDOS_*).
type Config = title.Config

// DefaultConfig uses the retail ports. The stock US account-creation capture
// uses the plain compression wrapper.
func DefaultConfig() Config {
	return Config{Name: "Commandos", Env: "COMMANDOS", AuthPort: 30060, SecurePort: 30061, PayloadMode: "plain", RelayMode: "adaptive", RelayFirstPort: 30600, RelayLastPort: 30727}
}

func LoadConfig(bind string, publicIP netip.Addr, stateDir string) (Config, error) {
	return DefaultConfig().Load(bind, publicIP, stateDir)
}
