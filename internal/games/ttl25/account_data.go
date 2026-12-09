package ttl25

import (
	"github.com/princebyyourlogic/quetzal/internal/protocol/ddl"

	"github.com/princebyyourlogic/quetzal/internal/storage/accounts"
)

// ValidateAccountData retains the title API for the shared Eidos profile codec.
func ValidateAccountData(public, private ddl.AnyData) error {
	return accounts.ValidateEidos(public, private)
}
