# Ranking gathering

`internal/service/ranking` keeps a title's single persistent bootstrap
**Ranking** gathering, a metadata record and not a playable session. The
client looks it up with MatchMaking 21/18 (FindByDescription) and creates it
with 21/1 when it is absent. Two clients can both find nothing, but only one
shared record is kept. 21/24 (FindInvitations) returns an empty list. Any
other call is refused as unsupported. The record is the tenant's `ranking`
document: in PostgreSQL, or `ranking.json` in the tenant's state directory with
`QUETZAL_STORAGE=files`.

| Title | `ranking.Spec` |
| --- | --- |
| 25 to Life | `Nonladder` / `NonladderRanking` |
| Project: Snowblind | `BO3Stats` / `BO3Stats` |

The title's router sends Ranking-type 21/1, 21/18 and 21/24 to the store.
Snowblind's Competition 26/1 asks whether a ranking ID exists (`Contains`).
