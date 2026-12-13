# Working on Quetzal

Quetzal implements Quazal Rendez-Vous online services for unmodified game
clients (PS2 and PSP titles so far). One server runs every title; each title
composes the shared Rendez-Vous core (authentication, tickets, secure
connections, accounts, NAT traversal) and shared services (health, ranking,
peer relay), and supplies its own records, rules and protocols. Read the
[README](README.md) and [architecture](docs/architecture.md) first, then the
[services](docs/services/README.md) and [components](docs/components.md) pages
and the title's notes under `docs/games/<key>/` before changing wire behavior.
Real-console compatibility is a requirement: client patches and emulator-only
fixes are out of scope.

## Where code goes

| Path | Owns |
| --- | --- |
| `cmd/quetzal` | Process entry point; the `titles` registration table, account merging and `-import-state` |
| `internal/app` | `QUETZAL_*` configuration, listener validation and binding, shared HTTP, logging (`WithUsers`), shutdown |
| `internal/game` | `game.Definition`: the contract between the process and a title |
| `internal/title` | Composes a title from transport options, Rendez-Vous hooks and a router (`title.Endpoints`) |
| `internal/protocol/{prudp,rmc,ddl,kerberos}` | Shared wire formats: PRUDP transport, RMC framing, DDL and StationURLs, tickets and key derivation |
| `internal/service` | `service.Router`, which dispatches a title's protocols |
| `internal/service/rendezvous` | The core: protocols 10, 11, 25 and 3, tickets, registrations, server calls |
| `internal/service/{health,ranking,peerrelay}` | Shared Health/Monitoring, the bootstrap Ranking gathering, the peer relay |
| `internal/admin` | The revival admin API (`docs/admin-api.md`) on the stats listener; a title adds features through `game.Definition.Admin` |
| `internal/storage` | `storage.Tenant` (documents, keys, lock), the file-backed `storage.Dir` and `storage.News` |
| `internal/storage/accounts` | The shared account store, name rules and per-title account data |
| `internal/storage/postgres` | PostgreSQL schema (`migrations/`), advisory locks and the state import |
| `internal/games/<key>` | One package per title (25 to Life is `ttl25`): its records, rooms, social and stats rules, relay policy |
| `tests/` | Black-box suites: per-title routing goldens in `tests/games/`, the UDP client harness in `tests/support/quazaltest` |
| `tools/`, `ghidra/scripts/` | Research helpers for your own discs; never imported by the server |

Start new behavior in the title's package. Shared packages never import a
concrete game or check a title's key: add an option or a hook instead. Move code
into a shared package only when two titles need the same contract and it can be
tested on its own; matching protocol numbers do not make titles
interchangeable, since field meanings, reply order and session lifetimes differ.
Adding a title follows [Adding a title](docs/services/README.md#adding-a-title)
(its `titles` entry needs an account-name suffix and, if it stored PIDs, a remap
function); also add its ports to [ports](docs/ports.md), its settings to
`compose.yaml` and `.env.example`, its DNS names to `configs/<key>.dns.yaml`,
its rows to the README tables and [components](docs/components.md), its key and
ports to `scripts/compose-smoke` (which CI runs), and a routing golden under
`tests/games/<package>/`.

## Work from client evidence

1. Identify the title, region, disc build and menu action. Trace the path
   through the client and the server before editing either side.
2. Establish wire behavior (command and field layouts, reply order, connection
   lifetime) from Ghidra (scripts in `ghidra/`), a redacted packet timeline or a
   retail test. Cite client addresses and retail runs in the title's notes, and
   label what was observed, what was read from client code, and what is still a
   candidate. Passing codec tests alone do not establish retail support.
3. Reproduce the problem over the wire with `tests/support/quazaltest` and add a
   focused regression case. Use synthetic accounts and frames; when a test
   reproduces a retail packet, keep only the public fields, not the capture.

A call nobody routes fails with a generic RMC error and logs `unsupported rpc`
with the router's `service`; add a route rather than widening a catch-all. Only
`AllowGuest` methods are open to guests. Keep account and room authority bound to
the ticket-proven connection, never to a client-claimed PID or address.

Changing a title's peer connectivity (StationURLs, NAT probes, relay) needs a
relay assessment in the pull request or `docs/games/<key>/`. Titles that let
players host use the [peer relay](docs/services/peerrelay.md) in `relay` or
`adaptive` mode; claim a fallback only with working-direct and blocked-direct
evidence. `direct` is an operator override for LAN testing, never a default.

## Verify

`scripts/go` runs the Go version pinned in [go.mod](go.mod) in Docker, offline;
download modules once with `QUETZAL_GO_NETWORK=1 scripts/go mod download`. CI
(`.github/workflows/ci.yml`) runs the equivalent of:

```sh
scripts/go fmt ./...
scripts/go vet ./...
scripts/go mod tidy -diff
scripts/go test ./...
scripts/test-postgres -race ./...   # disposable PostgreSQL, ~5 minutes
python3 tools/publication_audit.py --git
scripts/compose-smoke               # builds and starts the real stack, every game
```

`scripts/go test -race` needs cgo; use `scripts/test-postgres` or set
`QUETZAL_GO_IMAGE=golang:1.27.4`. A change to which service answers a call
changes a routing golden: regenerate it with
`scripts/go test ./tests/games/<pkg>/ -update` and review the diff, since an
unexpected change is a bug. The audit's `--git` mode reads only tracked and
staged files, so `git add` new files first. A push to `main` deploys to
production automatically ([deployment](docs/deployment.md#automatic-deployment)).

## Docs, logs and publication

Keep handwritten code comments to two lines; put protocol rationale in
`docs/games/<key>/` and link to it. Update `.env.example`, `compose.yaml`,
`docs/ports.md`, [deployment](docs/deployment.md) and the README together when a
setting or port changes. Record consulted or adapted outside work in
[THIRD_PARTY_NOTICES.md](THIRD_PARTY_NOTICES.md).

Logging follows [docs/logging.md](docs/logging.md): client IPs and account names
are logged on purpose; passwords or hashes, RMC arguments, message text, keys and
tickets never are. One `info` line per meaningful event, with the same event name
in every game; packet flows at `debug`.

Docs, tests and fixtures use only documentation addresses (192.0.2.0/24,
198.51.100.0/24, 203.0.113.0/24) and loopback; the audit rejects other IPv4
addresses, email addresses, home-directory paths and key material. Never commit
`.env` files, credentials, keys, database dumps, captures (`QUETZAL_CAPTURE_DIR`
output can hold credentials), logs, disc images, executables or decompiler
output.
