package ttl25

import (
	"sort"
	"strings"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/rmc"
)

const maxClanMembers = 64 // replacement policy; retail server limit not recovered

func (c *community) appendClan(b []byte, clan clanRecord, rank uint32) []byte {
	rank = c.clanRank(clan.ID)
	b = ddl.AppendU32(b, clan.ID)
	b = ddl.AppendString(b, clan.Abbr)
	b = ddl.AppendString(b, clan.Name)
	b = ddl.AppendU32(b, rank)
	b = ddl.AppendU32(b, uint32(c.clanRating(clan)))
	b = ddl.AppendU32(b, 0)
	b = ddl.AppendU32(b, uint32(len(clan.Members)))
	return ddl.AppendString(b, c.accountName(clan.Leader))
}
func (c *community) appendMember(b []byte, viewer, pid uint32, clan clanRecord) []byte {
	b = ddl.AppendU32(b, pid)
	b = ddl.AppendString(b, c.accountName(pid))
	b = ddl.AppendString(b, clan.Abbr)
	b = append(b, ddl.AppendBool(nil, clan.Leader == pid && pid != 0)...)
	b = append(b, ddl.AppendBool(nil, clan.Members[pid])...)
	b = append(b, ddl.AppendBool(nil, c.acceptsInvites(&c.state, pid))...)
	rooms := c.sessions.forPlayer(pid)
	b = ddl.AppendU32(b, uint32(len(rooms)))
	for _, room := range rooms {
		b = ddl.AppendAny(b, room)
	}
	b = append(b, ddl.AppendBool(nil, c.state.Friends[friendship(viewer, pid)])...)
	_, online := c.presence(pid)
	return append(b, ddl.AppendBool(nil, online)...)
}
func (c *community) appendClanInvitation(b []byte, inv clanInvitation) []byte {
	clan := c.state.Clans[inv.Clan]
	b = ddl.AppendU32(b, clan.ID)
	b = ddl.AppendString(b, clan.Abbr)
	b = ddl.AppendString(b, clan.Name)
	b = ddl.AppendString(b, c.accountName(inv.From))
	b = ddl.AppendU32(b, c.clanRank(clan.ID))
	b = ddl.AppendU32(b, uint32(len(clan.Members)))
	b = ddl.AppendString(b, c.accountName(inv.To))
	return append(b, ddl.AppendBool(nil, inv.Read)...)
}
func (c *community) clans(pid uint32, request rmc.Request) ([]byte, error) {
	r := ddl.NewReader(request.Args)
	s := &c.state
	clan, inClan := c.clanOf(s, pid)
	status := func(code uint32) []byte { return ddl.AppendU32(nil, code) }
	switch request.Method {
	case 17:
		if !r.Done() {
			return nil, ddl.ErrMalformed
		}
		b := c.appendClan(status(0), clan, 0)
		if !inClan {
			return append(b, emptyClanMember()...), nil
		}
		return c.appendMember(b, pid, pid, clan), nil
	case 19:
		if !r.Done() {
			return nil, ddl.ErrMalformed
		}
		ids := sortedPIDs(clan.Members)
		b := ddl.AppendU32(status(0), uint32(len(ids)))
		for _, id := range ids {
			b = c.appendMember(b, pid, id, clan)
		}
		return b, nil
	case 20:
		target := r.U32()
		if !r.Done() {
			return nil, ddl.ErrMalformed
		}
		other, ok := c.clanOf(s, target)
		if !ok {
			return appendIDs(status(0), nil), nil
		}
		return appendIDs(status(0), []uint32{other.ID}), nil
	case 21:
		id := r.U32()
		if !r.Done() {
			return nil, ddl.ErrMalformed
		}
		other, ok := s.Clans[id]
		code := uint32(0)
		if !ok {
			code = 4
		}
		return c.appendClan(status(code), other, 0), nil
	case 22:
		if !r.Done() {
			return nil, ddl.ErrMalformed
		}
		incoming, outgoing := []clanInvitation{}, []clanInvitation{}
		for _, inv := range s.ClanInvites {
			if inv.To == pid {
				incoming = append(incoming, inv)
			}
			if inv.From == pid {
				outgoing = append(outgoing, inv)
			}
		}
		sortInvites := func(v []clanInvitation) {
			sort.Slice(v, func(i, j int) bool {
				if v[i].Clan != v[j].Clan {
					return v[i].Clan < v[j].Clan
				}
				return v[i].To < v[j].To
			})
		}
		sortInvites(incoming)
		sortInvites(outgoing)
		b := ddl.AppendU32(status(0), uint32(len(incoming)))
		for _, inv := range incoming {
			b = c.appendClanInvitation(b, inv)
		}
		b = ddl.AppendU32(b, uint32(len(outgoing)))
		for _, inv := range outgoing {
			b = c.appendClanInvitation(b, inv)
		}
		return b, nil
	case 35:
		if !r.Done() {
			return nil, ddl.ErrMalformed
		}
		b := ddl.AppendU32(status(0), uint32(len(clan.Notices)))
		for _, notice := range clan.Notices {
			b = ddl.AppendString(b, notice.From)
			b = ddl.AppendString(b, notice.Body)
		}
		return b, nil
	case 37:
		count := r.U32()
		if !r.Done() || count > 100 {
			return nil, ddl.ErrMalformed
		}
		clans := c.rankedClans()
		if count < uint32(len(clans)) {
			clans = clans[:count]
		}
		b := ddl.AppendU32(nil, uint32(len(clans)))
		for i, clan := range clans {
			b = c.appendClan(b, clan, uint32(i+1))
		}
		return b, nil
	}
	var target, cid uint32
	var first, second string
	var flag bool
	switch request.Method {
	case 18:
		first = r.String(64)
		second = r.String(16)
	case 23, 24:
		first = r.String(255)
	case 25, 26, 27:
		cid = r.U32()
		first = r.String(255)
	case 28:
		flag = r.Bool()
	case 29, 31, 32, 33:
		target = r.U32()
	case 30, 36:
	case 34:
		first = r.String(1024)
	default:
		return nil, ddl.ErrMalformed
	}
	if !r.Done() {
		return nil, ddl.ErrMalformed
	}
	return c.transaction(func(s *communityState) ([]byte, error) {
		clan, inClan := c.clanOf(s, pid)
		canManage := inClan && (clan.Leader == pid || clan.Members[pid])
		switch request.Method {
		case 18:
			if inClan {
				if strings.EqualFold(clan.Name, first) && strings.EqualFold(clan.Abbr, second) {
					return status(0), nil
				}
				return status(8), nil
			}
			if !acceptsText(first) || !acceptsText(second) {
				return status(14), nil
			}
			for _, other := range s.Clans {
				if strings.EqualFold(other.Abbr, second) {
					return status(6), nil
				}
				if strings.EqualFold(other.Name, first) {
					return status(7), nil
				}
			}
			if len(s.Clans) >= 10000 {
				return status(1), nil
			}
			id := s.NextClan
			s.NextClan++
			s.Clans[id] = clanRecord{ID: id, Name: first, Abbr: second, Leader: pid, Members: map[uint32]bool{pid: false}, Notices: []clanNotice{}}
		case 23, 24:
			if !canManage {
				return status(2), nil
			}
			account, ok := c.accounts.Lookup(first)
			if !ok {
				return status(5), nil
			}
			key := clanInviteKey(clan.ID, account.PID)
			if request.Method == 24 {
				delete(s.ClanInvites, key)
				return status(0), nil
			}
			if _, ok := clan.Members[account.PID]; ok {
				return status(15), nil
			}
			if _, exists := s.ClanInvites[key]; exists || s.ClanBlocks[key] {
				return status(9), nil
			}
			if !c.acceptsInvites(s, account.PID) {
				return status(10), nil
			}
			if len(clan.Members) >= maxClanMembers {
				return status(13), nil
			}
			s.ClanInvites[key] = clanInvitation{Clan: clan.ID, From: pid, To: account.PID}
		case 25, 26, 27:
			key := clanInviteKey(cid, pid)
			inv, exists := s.ClanInvites[key]
			if !exists || !strings.EqualFold(c.accountName(inv.From), first) {
				return status(11), nil
			}
			other, ok := s.Clans[cid]
			if !ok {
				return status(4), nil
			}
			if request.Method == 25 {
				if inClan {
					return status(8), nil
				}
				if len(other.Members) >= maxClanMembers {
					return status(13), nil
				}
				if _, ok := other.Members[inv.From]; !ok {
					return status(11), nil
				}
				other.Members[pid] = false
				s.Clans[cid] = other
			}
			delete(s.ClanInvites, key)
			if request.Method == 27 {
				s.ClanBlocks[key] = true
			}
		case 28:
			s.AcceptInvites[pid] = flag
		case 29:
			if !canManage {
				return status(2), nil
			}
			officer, exists := clan.Members[target]
			if !exists {
				return status(3), nil
			}
			if target == clan.Leader || officer && clan.Leader != pid {
				return status(2), nil
			}
			delete(clan.Members, target)
			s.Clans[clan.ID] = clan
			s.Kicked[target] = true
		case 30:
			if !inClan {
				return status(0), nil
			}
			if clan.Leader == pid && len(clan.Members) > 1 {
				return status(12), nil
			}
			delete(clan.Members, pid)
			if len(clan.Members) == 0 {
				delete(s.Clans, clan.ID)
				for key, inv := range s.ClanInvites {
					if inv.Clan == clan.ID {
						delete(s.ClanInvites, key)
					}
				}
			} else {
				s.Clans[clan.ID] = clan
			}
		case 31, 32, 33:
			if !inClan || clan.Leader != pid {
				return status(2), nil
			}
			officer, exists := clan.Members[target]
			if !exists {
				return status(3), nil
			}
			if target == pid {
				return status(2), nil
			}
			if request.Method == 33 {
				if !officer {
					return status(2), nil
				}
				clan.Members[pid] = true
				clan.Leader = target
				clan.Members[target] = false
			} else {
				clan.Members[target] = request.Method == 31
			}
			s.Clans[clan.ID] = clan
		case 34:
			if !canManage {
				return status(2), nil
			}
			if !acceptsText(first) {
				return status(14), nil
			}
			clan.Notices = append(clan.Notices, clanNotice{From: c.accountName(pid), Body: first})
			if len(clan.Notices) > 100 {
				clan.Notices = clan.Notices[len(clan.Notices)-100:]
			}
			s.Clans[clan.ID] = clan
		case 36:
			delete(s.Kicked, pid)
		}
		return status(0), nil
	})
}

func emptyClanMember() []byte {
	b := ddl.AppendU32(nil, 0)
	b = ddl.AppendString(b, "")
	b = ddl.AppendString(b, "")
	b = append(b, 0, 0, 0)
	b = ddl.AppendU32(b, 0)
	return append(b, 0, 0)
}
