# Stats document

`GET /api/v1/stats` on the loopback stats listener (`QUETZAL_STATS_BIND`,
default `127.0.0.1`, and `QUETZAL_STATS_PORT`, default 18130, beside
`/healthz`) returns the revival-stats/v1 document every revival service
serves: each enabled title's players online and open lobbies, with their game
type, map and settings, and no names or addresses. [The stats API](../stats-api.md)
is the shared contract, copied verbatim from the other services' spec, and
[`tests/stats/testdata/stats-v1.schema.json`](../../tests/stats/testdata/stats-v1.schema.json)
its schema. The public HTTP listener (`QUETZAL_HTTP_PORT`), which serves the
games' patch paths, answers 404 for it. Never route the stats listener through
a public web server location.

## How Quetzal builds it

`internal/app` ([`stats.go`](../../internal/app/stats.go)) serves the
document. For each enabled title, in `QUETZAL_GAMES` order, it calls the
title's `game.Definition.Stats` hook. That hook copies the title's own
registrations and rooms under the title's locks, without storage calls, and
returns counts plus a `game.Lobby` per room. The app then enforces the
schema's limits: unknown values become `null`, `game_type` and `map` are cut
to 128 characters, attribute keys that are not snake_case and values that are
not strings, numbers or booleans are dropped, and `players_in_lobbies` never
exceeds `players_online`. A title without a hook appears with nobody online.
Requests are not logged.

Shared code never interprets a title's rooms: each game package decides which
gatherings are lobbies, what "playing" means and which fields are safe to
publish, and documents that in a "Stats" section of its notes:
[25 to Life](../games/25tolife/analysis.md#stats),
[Snowblind](../games/snowblind/protocols.md#stats),
[World Championship Cards](../games/wcc/analysis.md#stats),
[Commandos](../games/commandos/matchmaking.md#stats),
[Test Drive Unlimited](../games/tdu/sessionmaster.md#stats) and
[Rainbow Six Vegas](../games/rsvpsp/analysis.md#stats).

Tenants may not claim `/api` or anything under `/api/`, so a title's
retail paths, or a single title's catch-all `/` handler, cannot shadow the
document.

## Tests

[`tests/stats`](../../tests/stats/stats_test.go) signs players in over UDP
with `tests/support/quazaltest`, hosts a 25 to Life room and starts its round,
then reads the document from the running server. It validates the document
against the schema, checks that no account, room or level name, address or
port appears in it, and that a title with nobody online is still listed.
