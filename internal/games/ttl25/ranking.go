package ttl25

import (
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"

	"github.com/dead-game-entrepreneurs/quetzal/internal/service/ranking"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
)

var rankingSpec = ranking.Spec{Description: "Nonladder", Name: "NonladderRanking"}

type rankingStore struct{ *ranking.Store }

func openRanking(doc storage.Doc) (*rankingStore, error) {
	store, err := ranking.Open(doc, rankingSpec)
	return &rankingStore{store}, err
}
func (s *rankingStore) handle(pid uint32, request rmc.Request) ([]byte, error) {
	return s.Store.Handle(pid, request)
}
func validateRanking(data ddl.AnyData, creating bool) error {
	return ranking.Validate(data, creating, rankingSpec)
}
