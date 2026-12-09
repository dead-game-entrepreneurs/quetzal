package app

import (
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/state"
	"os"
)

// OpenState retains the existing API; key persistence is shared by adapters.
func OpenState(directory string) (*os.File, kerberos.Key, error) { return state.Open(directory) }
func principalKey(directory string) (kerberos.Key, error)        { return state.PrincipalKey(directory) }
func lockState(directory string) (*os.File, error)               { return state.Lock(directory) }
