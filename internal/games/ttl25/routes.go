package ttl25

import (
	"log/slog"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/prudp"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
	"github.com/dead-game-entrepreneurs/quetzal/internal/service"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
)

// routes composes the protocols 25 to Life uses on its secure server.
func routes(log *slog.Logger, sessions *sessionRegistry, community *community, ranking *rankingStore) *service.Router {
	r := service.NewRouter("25tolife", log)
	// MatchMaking (21): TTLSession/TTLRound gatherings, reports and the
	// shared Nonladder Ranking gathering (21/1 of another type, 21/18, 21/24).
	r.Protocol(21, func(_ prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return ranking.handle(pid, request)
	})
	r.Method(21, 1, func(peer prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		reader := ddl.NewReader(request.Args)
		if typeName := reader.String(255); typeName == "TTLSession" || typeName == "TTLRound" {
			return sessions.register(peer, pid, request.Args)
		}
		return ranking.handle(pid, request)
	})
	r.Method(21, 2, func(peer prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return sessions.unregister(peer, pid, request.Args)
	})
	r.Method(21, 31, func(peer prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return community.gatheringReport(peer, pid, request.Args)
	})
	r.Methods(21, []uint32{4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16, 20, 21, 22, 23, 24, 26, 27, 28, 29, 30}, sessions.operation)
	// MatchMakingExt (50).
	r.Protocol(50, sessions.extension)
	// Competition: 15/1 and 26/1 read the competition list; 26/2 registers a
	// round for a competition.
	competition := func(_ prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return community.competition(pid, request.Args)
	}
	r.Method(15, 1, competition)
	r.Method(26, 1, competition)
	r.Method(26, 2, func(peer prudp.Peer, pid uint32, request rmc.Request) ([]byte, error) {
		return sessions.registerCompetitionRound(peer, pid, request.Args)
	})
	// Eidos title protocol (101): friends, clans, statistics and messages;
	// 101/2 searches sessions.
	r.Protocol(101, community.handle)
	r.Method(101, 2, sessions.searchFor)
	return r
}
