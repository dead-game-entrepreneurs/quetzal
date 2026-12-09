package ttl25

import (
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

// ValidateAccountData retains the title API for the shared Eidos profile codec.
func ValidateAccountData(public, private ddl.AnyData) error {
	return accounts.ValidateEidos(public, private)
}
