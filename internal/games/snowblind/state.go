package snowblind

import (
	"encoding/json"
	"errors"

	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

// Save tenant state before publishing it in memory. Social and stat stores
// share private permissions and the same atomic replacement protocol.
func saveState(doc storage.Doc, value any, limit int) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	// New files stay within limit, newline included. Loaders allow one more
	// byte: earlier releases checked the limit before adding the newline.
	if len(b)+1 > limit {
		return errors.New("Snowblind state capacity exceeded")
	}
	return doc.Replace(append(b, '\n'))
}
