<p align="center"><img src="docs/images/quetzal-logo.png" alt="Quetzal" width="480"></p>

# Quetzal

An open implementation of Quazal's Rendez-Vous online services, so unmodified
games built on the Quazal SDK can sign in and play online again.

Quazal's middleware ran the online side of many 2000s games across consoles,
handhelds and PC. Quetzal speaks the stock client protocols (PRUDP transport,
Kerberos-style sign-in, RMC calls and the standard protocol services), so a game
needs no patches: point its hostnames at the server and play. One server runs
every supported game, and players use one account in all of them.

## How it works

Every Quazal title talks to the same core: an authentication server that issues
tickets and a secure server that accepts them, running the SDK's shared protocols
(accounts, NAT traversal, matchmaking, friends, rankings, notifications). Quetzal
implements that core once, and each game composes the services it uses and adds
its own record formats and rules, so adding a game means writing those pieces,
not a new server.

- [Components](docs/components.md): each Quazal building block, which games use it and where it lives
- [Services](docs/services/README.md): the shared Rendez-Vous core, accounts, health, ranking and the peer relay
- [Architecture](docs/architecture.md): how titles compose services, and adding a title
- [Deployment](docs/deployment.md): configuration, PostgreSQL, backups, upgrades and automatic deployment
- [Ports and packet identification](docs/ports.md)
- [Logging](docs/logging.md)
- Per-game notes: `docs/games/<key>/`

## Supported games

| Game | Key | Platform | Status |
| --- | --- | --- | --- |
| 25 to Life | `25tolife` | PS2 | Tested in game: accounts, hosting, joining, relay play, friends, clans, stats |
| Project: Snowblind | `snowblind` | PS2 | Tested in game: matches, friends, clans, stats; some clan operations pending |
| World Championship Cards | `wcc` | PS2 | Tested on a LAN with up to three players; Internet play untested |
| Commandos Strike Force | `commandos` | PS2 | Tested on a LAN: matchmaking and relay joins; full rounds untested |
| Test Drive Unlimited | `tdu` | PS2 | Experimental: sign-in and online entry tested; multiplayer driving untested |
| Tom Clancy's Rainbow Six Vegas | `rsvpsp` | PSP | Early: accounts and multi-round matches tested in PPSSPP |

`QUETZAL_GAMES` (comma-separated keys) picks the games a server runs; the
default is `25tolife`. Each game's notes list what has been verified, how, and
what is still open. Other Quazal titles need their own adapter.

## Running a server

Requires Docker with Compose on a Linux host.

```sh
cp .env.example .env
chmod 600 .env
mkdir -m 700 data
# Set QUETZAL_PUBLIC_IP (the IPv4 players reach), QUETZAL_GAMES,
# POSTGRES_PASSWORD and QUETZAL_DB_PASSWORD (openssl rand -hex 24).
docker compose up -d --build --wait
docker compose ps   # both services healthy
```

Compose starts PostgreSQL and Quetzal; to use a PostgreSQL server shared with
other services instead, see
[Using an external PostgreSQL](docs/deployment.md#using-an-external-postgresql).
Quetzal uses host networking so it sees
players' real addresses; on a host with several IPv4 addresses, set
`QUETZAL_BIND` to the one it should use. Startup refuses overlapping ports and
unknown game keys rather than guessing. [Deployment](docs/deployment.md) covers
every setting, backups, upgrades and moving an older installation's state into
PostgreSQL.

### DNS redirects

Point these names at the server for each enabled game:

| Game | Names |
| --- | --- |
| `25tolife` | `ttlliveps2.quazal.net`, `ttl1.quazal.net`, `ttl2.quazal.net`, `ttl3.quazal.net`, `ttl1.patch.eidos.com`, `ttl2.patch.eidos.com`, `ttl3.patch.eidos.com` |
| `snowblind` | `sbusps2.quazal.net`, `sb1.patch.eidos.com`, `sb2.patch.eidos.com`, `sb3.patch.eidos.com` |
| `wcc` | `wcclive.quazal.net` |
| `commandos` | `cxliveSCEA.quazal.net` |
| `tdu` | `tdulive.quazal.net` |
| `rsvpsp` | `rsvegaspsp.quazal.net` |

`configs/<key>.dns.yaml` has a revive-dns example for each (replace its
documentation address). PS2 games also need DNAS, a separate service that is not
part of this repository; keep your existing DNAS routing. The PSP game has none.

Two games check for patches over HTTP on TCP 80, which your web server answers:
25 to Life requests `/TTL/final-version.txt` (serve an empty 404), and Snowblind
requests `/psb1a/scea.txt` (proxy `/psb1a/` to Quetzal's HTTP listener, port
8082 by default, for its no-update manifest).

### Ports to open

Defaults for each enabled game (UDP unless noted; see
[docs/ports.md](docs/ports.md) for overrides and neighbouring services):

| Game | Sign-in and services | Relay pool |
| --- | --- | --- |
| `25tolife` | 30120, 30121; alternates 10100, 10105, 10110 | 30200-30327 |
| `snowblind` | 13015, 13016 | 30800-30927 |
| `wcc` | 30280, 30281 | none |
| `commandos` | 30060, 30061 | 30600-30727 |
| `tdu` | 30200, 30201; native 8124, 8122 | none |
| `rsvpsp` | 30380, 30381 | none |

25 to Life's default relay pool overlaps TDU's and WCC's ports: when running
them together, move it (for example `QUETZAL_RELAY_FIRST_PORT=30400`,
`QUETZAL_RELAY_LAST_PORT=30527`). Plus TCP 80 on your web server for the patch
checks. The bundled PostgreSQL listens on loopback only.

### Relay

Games that let players host can route gameplay through the server's relay, so
players behind NAT or carrier-grade NAT can host and join. `adaptive` (the
Compose default) offers a direct connection first and the relay as a fallback;
`relay` always forwards; `direct` never does and is meant for LAN tests. Set it
with `QUETZAL_RELAY_MODE` for 25 to Life, `QUETZAL_SNOWBLIND_RELAY_MODE` and
`QUETZAL_COMMANDOS_RELAY_MODE`. See the [peer relay](docs/services/peerrelay.md).

## Accounts, data and logs

One account, password and player ID work in every game. Accounts, profiles,
friends, clans, statistics and each game's keys live in PostgreSQL (the
`quetzal-postgres` volume); rooms are not persisted. The legacy protocol sends a
password-derived hash that works as the credential, so players should use a
password unique to these games. Back up with `pg_dump`
([details](docs/deployment.md#state-and-upgrades)).

`GET /api/v1/stats` on the loopback stats listener (`127.0.0.1:18130`,
`QUETZAL_STATS_BIND` and `QUETZAL_STATS_PORT`) returns a public, read-only document of
each enabled game's online players and open rooms, with their game type, map
and settings but no names or addresses ([stats API](docs/stats-api.md)).
The same listener serves the revival admin API under `/api/admin/v1`, which
Revival Hub uses to edit 25 to Life's message of the day. It is off unless
`QUETZAL_ADMIN_TOKEN_FILE` names a token file
([admin API](docs/services/admin.md), [setup](docs/deployment.md#admin-api)).

Logs contain client IP addresses and account names, so keep them as private as
the database; passwords, message text, keys and tickets are never logged
([logging](docs/logging.md)).
`QUETZAL_LOG_LEVEL=debug` adds packet flows, and `QUETZAL_CAPTURE_DIR` records
full payloads for protocol research (private: they can contain credentials).

## Development

`scripts/go` runs the pinned Go toolchain in Docker, offline; download modules
once with the network allowed.

```sh
QUETZAL_GO_NETWORK=1 scripts/go mod download
scripts/go fmt ./...
scripts/go vet ./...
scripts/go mod tidy -diff
scripts/go test ./...
scripts/test-postgres -race ./...   # PostgreSQL and the race detector, as CI runs them
python3 tools/publication_audit.py --git
scripts/compose-smoke               # builds and starts the real stack, every game
```

Black-box tests live in `tests/`, including a UDP client harness
(`tests/support/quazaltest`) and per-game routing goldens that pin which service
answers every protocol and method; unit tests sit next to the code. CI checks
formatting and tidy module files, runs vet and the whole suite against
PostgreSQL with the race detector, runs the publication audit, builds the image
and starts the real Compose stack with every game enabled. A push to `main`
that passes it is deployed automatically, which restarts the server
([automatic deployment](docs/deployment.md#automatic-deployment)).
Pull requests are reviewed by CodeRabbit (`.coderabbit.yaml`); adding a game or
changing its peer connectivity needs a relay assessment, as described in
[Adding a title](docs/services/README.md#adding-a-title).

Research tools for analysing your own discs are under `tools/` and
`ghidra/scripts/` ([research notes](docs/research.md)). No disc images,
executables, decompiler exports, captures or account state are distributed.

## Acknowledgments

Quetzal builds on earlier revival work, notably the PSHome-MultiServer
contributors' Quazal implementation and michal-kapala's 25tl-rdv research.
Quetzal is an independent compatibility project, unaffiliated with Quazal,
Ubisoft, Eidos, Atari or the games' publishers.

## License

Original project code is licensed under **GPLv3**. Referenced code and the Go
modules shipped in the image keep their [third-party notices](THIRD_PARTY_NOTICES.md).
