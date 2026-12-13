# Services

A Quazal title is not a server of its own. Each title runs the shared
**Rendez-Vous core** and adds the protocols it uses. A game package says only
what is specific to its title. [Components](../components.md) lists every SDK
component and which titles use it.

## How a title is composed

`internal/games/<key>` builds a `game.Definition`. Its `NewServices` calls
`title.Endpoints` with a `title.Services` value that has three parts:

- **Transport**: the title's PRUDP dialect on its auth and secure endpoints.
  That covers the checksum seed, payload wrapper, datagram size, retries,
  keepalives and connectionless USER handlers. `title.Retail(seed)` is the
  retail-sized plain profile that 25 to Life, WCC and Rainbow Six Vegas share.
  `title.Payload(seed, mode)` serves titles whose wrapper an operator selects.
- **Rendezvous**: the title's [core](rendezvous.md) policy and hooks. These
  are the signup principal, password change, StationURL scheme, account data
  schema, whether a new registration retires older ones, and connection
  lifecycle, NAT and server-call hooks.
- **Router**: the protocols the title composes on its secure server.

```go
router := service.NewRouter("wcc", log)
router.Protocol(21, gatherings.matchmaking) // MatchMaking
router.Protocol(50, gatherings.extension)   // MatchMakingExt
health.Register(router)                     // Health 18 / Monitoring 19
hooks := rendezvous.Options{SingleRegistration: true,
	GameRegistered: gatherings.registered, GameDisconnect: gatherings.disconnect, ...}
return title.Endpoints(sockets, observe, title.Services{Name: "wcc", PublicIP: ip, Key: key,
	Accounts: store, Log: log, Transport: title.Same(title.Retail(ChecksumSeed)),
	Rendezvous: hooks, Router: router})
```

Sockets arrive in auth, secure order. Any further sockets are alternate auth
endpoints (25 to Life's `ttl1`–`ttl3`). TDU passes its first two sockets to
`title.Endpoints` and serves its native master and proxy itself.

## Router

`service.Router` dispatches every RMC call that the core does not own. A
route for one (protocol, method) pair wins over a route for a whole protocol.
`AllowGuest` opens a single method to registered guests; all other title
calls need a ticket-proven, registered named account, which the core checks
before routing.

A call nobody routed is refused with a generic RMC failure. So is a call
whose handler returns `service.Unsupported(...)`. Both are logged as
`unsupported rpc` with the router's `service`, the protocol, method, PID and
argument size. The arguments themselves are never logged, because they can hold password hashes
and private profile fields.

## Services

| Package | Role | Owns | Title supplies |
| --- | --- | --- | --- |
| [`service/rendezvous`](rendezvous.md) | Rendez-Vous core: authentication and secure servers | TicketGranting 10, SecureConnection 11, AccountManagement 25, NATTraversal 3, connection table, ticket book, reply cache, server calls | policy and hooks (`rendezvous.Options`) |
| [`storage/accounts`](accounts.md) | Account persistence | the shared accounts (PostgreSQL rows, or `accounts.json` with file storage), name policy, account data records, the Eidos schema | name policy, data schema |
| [`service/health`](health.md) | Health and Monitoring | PingDaemon 18/1, 19/1 | whether to register it |
| [`service/ranking`](ranking.md) | Bootstrap Ranking gathering | the `ranking` document, MatchMaking 21/1, 21/18 and 21/24 for the Ranking record | description and name (`ranking.Spec`) |
| [`service/peerrelay`](peerrelay.md) | Native peer relay (Quetzal addition) | relay pool, pair leases, endpoint proofs, forwarding | candidate ordering, admission, URL rewriting |
| `storage`, `storage/postgres` | Title state | each title's documents, keys and lock; the PostgreSQL schema, advisory locks and state import | — |
| `storage/jsonfile` | State files (`QUETZAL_STORAGE=files`) | atomic private replacement | — |
| [`app` stats](stats.md) | Public stats document (Quetzal addition) | `GET /api/v1/stats`, its schema limits and the reserved `/api/` paths | name, platform and a live snapshot (`game.Definition.Stats`) |
| [`admin`](admin.md) | Revival admin API (Quetzal addition) | `/api/admin/v1`: token, actor, routing, errors and the `admin change` log | its features (`game.Definition.Admin`): descriptor, rules and how the game reads the items |

Title protocols stay in the game package because each title has its own
records and rules: MatchMaking gatherings, Friends, Spark, the Eidos and
BO3 protocols and TDU's native services. They use the shared
`protocol/ddl` codecs and register on the router like any service.

## Adding a title

1. Find the access key, ports and payload wrapper on the disc. Pick a
   transport profile.
2. Write `internal/games/<package>/game.go` (the package is usually the key;
   25 to Life's is `ttl25`). Open the account store, build the router with the
   protocols the title calls, set the core hooks it needs and return the
   `game.Definition`.
3. Register the key in `cmd/quetzal/main.go` (`titles`), with its merge
   suffix and, if the title saved PIDs before accounts were shared, a `remap`
   function. Set the definition's `Name`, `Platform` and `Stats` hook
   ([stats](stats.md)). When its accounts merge into the shared store, an account whose
   name already exists there joins that shared account and keeps the shared
   name and password; the suffix (`name_<suffix>`) applies only when another
   account from the same title has already joined that shared account.
4. Add `tests/games/<package>/routing_test.go` and generate its golden with
   `scripts/go test ./tests/games/<package>/ -update`.
5. Add its settings to `.env.example` and `compose.yaml`, its ports to
   [ports](../ports.md), its DNS names to `configs/<key>.dns.yaml`, and its rows
   to the README tables and [components](../components.md). Add its key and
   ports to `scripts/compose-smoke`, which CI runs. Document the title under
   `docs/games/<key>/`, with a relay assessment if players can host.
