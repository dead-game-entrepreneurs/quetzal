package ttl25

import (
	"strings"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"

	"github.com/dead-game-entrepreneurs/quetzal/internal/service"
)

// socialBootstrap supplies initial empty social/statistics state. Mutation and
// populated statistics remain unsupported. Access is gated by the shared
// service's registered named-account proof before calling this adapter.
func socialBootstrap(request rmc.Request) ([]byte, error) {
	if request.Protocol != 101 {
		return nil, service.Unsupported("unsupported social protocol")
	}
	switch request.Method {
	case 5, 7: // GetTopPlayers / GetLadderStats: no reported statistics yet.
		r := ddl.NewReader(request.Args)
		if request.Method == 7 {
			r.U32()
		} // pivot PID
		count := r.U32()
		if !r.Done() || count > 100 {
			return nil, ddl.ErrMalformed
		}
		return ddl.AppendU32(nil, 0), nil
	case 8: // GetAlerts: friend, clan and match invitation PID lists.
		if len(request.Args) != 0 {
			return nil, ddl.ErrMalformed
		}
		return make([]byte, 12), nil
	case 16, 38: // FriendsQuery / GetMessageOfTheDay: SDK locale String.
		r := ddl.NewReader(request.Args)
		r.String(64)
		if !r.Done() {
			return nil, ddl.ErrMalformed
		}
		if request.Method == 38 {
			return ddl.AppendString(nil, ""), nil
		}
		return ddl.AppendU32(nil, 0), nil
	case 10: // FilterText returns one bool: true means the text is accepted.
		r := ddl.NewReader(request.Args)
		text := r.String(255)
		if !r.Done() {
			return nil, ddl.ErrMalformed
		}
		if acceptsText(text) {
			return []byte{1}, nil
		}
		return []byte{0}, nil
	case 17: // ClanGetMyClanInfo: status u32, EidosClanProps, EidosClanMember.
		if len(request.Args) != 0 {
			return nil, ddl.ErrMalformed
		}
		// This title uses zero for the application status (not Quazal qResult).
		b := ddl.AppendU32(nil, 0)
		// Concrete structs serialize fields directly, without AnyData headers.
		b = ddl.AppendU32(b, 0)     // no clan ID
		b = ddl.AppendString(b, "") // abbreviation
		b = ddl.AppendString(b, "") // name
		for range 4 {
			b = ddl.AppendU32(b, 0)
		} // rank, rating, kills, member count
		b = ddl.AppendString(b, "") // leader
		b = ddl.AppendU32(b, 0)     // no clan-member identity
		b = ddl.AppendString(b, "") // player
		b = ddl.AppendString(b, "") // clan abbreviation
		b = append(b, 0, 0, 0)      // leader, officer, accepting invitations
		b = ddl.AppendU32(b, 0)     // no member gatherings
		b = append(b, 0, 0)         // friend, online
		return b, nil
	case 6: // GetStatsForPlayers: bounded list of PIDs, not a friend query.
		r := ddl.NewReader(request.Args)
		n := r.U32()
		if n > 256 {
			return nil, ddl.ErrMalformed
		}
		for range n {
			r.U32()
		}
		if !r.Done() {
			return nil, ddl.ErrMalformed
		}
		// No statistic records exist until the reporting service is implemented.
		return ddl.AppendU32(nil, 0), nil
	default:
		return nil, service.Unsupported("unsupported social method")
	}
}

func acceptsText(text string) bool {
	if strings.TrimSpace(text) == "" {
		return false
	}
	for _, b := range []byte(text) {
		if b < 0x20 || b == 0x7f {
			return false
		}
	}
	return true
}
