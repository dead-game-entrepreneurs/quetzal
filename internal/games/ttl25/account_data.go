package ttl25

import (
	"github.com/princebyyourlogic/quetzal/internal/protocol/quazal"

	"github.com/princebyyourlogic/quetzal/internal/protocol/ddl"
)

// ValidateAccountData retains the title API for the shared Eidos profile codec.
func ValidateAccountData(public, private ddl.AnyData) error {
	return quazal.ValidateEidosAccountData(public, private)
}
