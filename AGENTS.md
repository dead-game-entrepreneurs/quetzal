# Working on Quetzal

Quetzal implements Quazal Rendez-Vous online services for unmodified retail
clients of several PS2 and PSP titles. Read the [README](README.md) for setup,
[architecture](docs/architecture.md) for runtime ownership and persistence, and
[services](docs/services/README.md) for how a title is composed. Each title's
evidence and test status live under `docs/games/<key>/`; read them before
changing that title's wire behavior. Real-console compatibility is a
requirement: client patches and emulator-only fixes are out of scope.

## Where code goes

| Path | Owns |
| --- | --- |
| `cmd/quetzal` | Process startup, the `titles` registration table, account merging and `-import-state` |
| `internal/app` | Configuration (`QUETZAL_*`), listener validation and binding, shared HTTP, shutdown |
| `internal/game` | `game.Definition`: the contract between the process and a title |
| `internal/title` | Composes a title from transport options, Rendez-Vous hooks and a router (`title.Endpoints`) |
| `internal/protocol/prudp`, `rmc`, `ddl`, `kerberos` | Shared wire formats: PRUDP transport, RMC framing, DDL/StationURL, tickets and key derivation |
| `internal/service` | `service.Router`, which dispatches a title's protocols |
| `internal/service/rendezvous` | The core: protocols 10, 11, 25 and 3, tickets, registrations, server calls |
| `internal/service/health`, `ranking`, `peerrelay` | Shared Health/Monitoring, the bootstrap Ranking gathering, the native peer relay |
| `internal/storage` | `storage.Tenant` (documents, keys, lock) and the file-backed `storage.Dir` |
| `internal/storage/accounts` | The shared account store, name rules and account data schemas |
| `internal/storage/postgres` | PostgreSQL schema (`migrations/`), advisory locks and the state import |
| `internal/games/<key>` | One package per title (25 to Life is `ttl25`): its records, rooms, social and stats rules, relay policy |
| `tests/` | Black-box tests: per-title routing goldens in `tests/games/`, the UDP client harness in `tests/support/quazaltest` |
| `tools/`, `ghidra/scripts/` | Research helpers for your own discs; never imported by the server |

Start new behavior in the title's package. Shared packages must not import a
concrete game. Move code into a shared package only when two titles need the
same contract and you can test it on its own. Matching protocol numbers do not
make titles interchangeable: field meanings, reply order and session lifetimes
differ, so keep those choices visible in each adapter. The add-a-title steps
are in [services](docs/services/README.md#adding-a-title); the registration
entry in `cmd/quetzal/main.go` also needs an account-name suffix and, if the
title stores PIDs, a remap function.

## Work from client evidence

1. Identify the title, region, disc build and menu action. Trace the path through
   the client and the server before editing either side.
2. Check command and field layouts, reply order and connection lifetime against
   Ghidra, a redacted packet timeline or a reproducible retail test. Cite the
   executable address in a short comment, as existing handlers do. Say what the
   client sent, what the server inferred and what is still open.
3. Reproduce the problem through the normal handler and add a focused regression
   test next to it. Use synthetic accounts and frames; when a test reproduces a
   retail packet, keep only the public fields, not the capture.
4. Update the title's notes when you establish protocol behavior or change a
   compatibility decision. Keep implemented, statically inferred and
   confirmed-in-game behavior distinct. Passing codec tests alone does not
   establish retail support.

A call nobody routes fails with a generic RMC error and logs `unsupported rpc`
with the router's `service`. Add a route rather than widening a catch-all. Only `AllowGuest` methods
are open to guests; keep account and room authority bound to the
ticket-proven connection, never to a client-claimed PID or address.

## Verify changes

`scripts/go` runs the toolchain pinned in [go.mod](go.mod) in Docker, offline.
Download modules once with the network allowed, then run:

```sh
QUETZAL_GO_NETWORK=1 scripts/go mod download
scripts/go fmt ./...
scripts/go vet ./...
scripts/go test ./...
scripts/go mod tidy -diff
scripts/test-postgres -race ./...   # disposable PostgreSQL and the race detector, ~5 minutes
python3 tools/publication_audit.py --git
scripts/compose-smoke               # builds and starts the real stack, every game
```

A change to which service answers a call changes a routing golden. Regenerate
it with `scripts/go test ./tests/games/<pkg>/ -update` and review the diff;
an unexpected change is a bug. Changes to `compose.yaml` or `.env.example`
should still pass
`POSTGRES_PASSWORD=ci-check QUETZAL_DB_PASSWORD=ci-check docker compose --env-file .env.example config --quiet`.
CI ([.github/workflows/ci.yml](.github/workflows/ci.yml)) runs the equivalent, starting the
real Compose stack with every game, and a passing push to `main` deploys and restarts the
live server. `scripts/go test -race` needs cgo; use `scripts/test-postgres` or set
`QUETZAL_GO_IMAGE=golang:1.27.4`.

## Documentation and security

Update `.env.example`, `compose.yaml`, the README tables (games, DNS names,
ports) and [deployment](docs/deployment.md) when an operator-facing setting
changes. Put DNS examples in `configs/<key>.dns.yaml`. Docs and README may use
only documentation addresses (192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24)
and loopback; the publication audit enforces this. Record consulted or adapted
outside work in [THIRD_PARTY.md](THIRD_PARTY.md).

Never commit `.env` files, credentials, keys, database dumps, packet captures,
disc images, executables or decompiler exports. Logging follows
[docs/logging.md](docs/logging.md): client IPs and account names are logged on
purpose, but never passwords or hashes, RMC arguments, message text, keys or
tickets; log protocol, method, PID and sizes instead. One `info` line per
meaningful event, with the same event name in every game; packet flows at `debug`. Captures from
`QUETZAL_CAPTURE_DIR` can hold credentials and stay private.
