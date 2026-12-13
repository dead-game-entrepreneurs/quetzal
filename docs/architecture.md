# Quetzal architecture

Quetzal replaces Quazal online services for unmodified retail clients. The
retail-tested adapter targets 25 to Life on PS2; experimental TDU, World
Championship Cards, Commandos Strike Force and Project: Snowblind PS2 adapters
and a Rainbow Six Vegas PSP adapter share the runtime.
Real-console compatibility is a design requirement; client patches and
emulator-only changes are outside the project.
The layout follows Angelware while keeping Quazal framing, service numbers,
cryptography and traversal independent from DemonWare.

## Packages

| Package | Responsibility |
| --- | --- |
| `cmd/quetzal` | Process startup and the table of registered titles |
| `internal/app` | Configuration, listeners, state ownership and shutdown |
| `internal/game` | Tenant definitions, service factories, HTTP mounts and lazy UDP reservations |
| `internal/title` | Composes a title: transport profiles, the auth/secure endpoint pair, shared operator config |
| `internal/protocol/prudp` | Framing, checksums, connection cookies, reliability, retries, reassembly and raw/LZO payloads |
| `internal/protocol/rmc` | RMC request/response framing and result codes |
| `internal/protocol/ddl` | DDL primitives, AnyDataHolder, the Gathering base record and StationURL |
| `internal/protocol/kerberos` | Password key derivation, ticket containers and secure CONNECT proofs |
| `internal/service` | The router that dispatches a title's protocols |
| `internal/service/rendezvous` | Rendez-Vous core: TicketGranting, SecureConnection, AccountManagement, NATTraversal, tickets and server calls |
| `internal/service/health` | Health and Monitoring pings |
| `internal/service/ranking` | The persistent bootstrap Ranking gathering |
| `internal/service/peerrelay` | Shared native pair relay, endpoint proofs, adaptive activation and lifecycle |
| `internal/admin` | The revival admin API on the loopback stats listener: token, actor, routing and logging; titles supply the features ([admin](services/admin.md)) |
| `internal/storage` | `storage.Tenant` (a title's documents, keys and lock), the file-backed `storage.Dir` and `storage.News` (news items) |
| `internal/storage/accounts` | The shared accounts, name policy and account data schemas |
| `internal/storage/postgres` | PostgreSQL schema and migrations, advisory locks and the one-time state import |
| `internal/storage/jsonfile` | Atomic private state files |
| `internal/games/ttl25` | Eidos records, matchmaking, social operations, statistics and native relay policy |
| `internal/games/tdu` | TDU tenant composition, native transport, sessions/presence, peer admission and title data |
| `internal/games/wcc` | World Championship Cards gatherings, host migration and server calls |
| `internal/games/snowblind` | BO3Match/rounds, friends/clans, receipt-based stats, leaderboards and native relay policy |
| `internal/games/commandos` | Commandos signup policy, gatherings, regex discovery and peer-introduction admission |
| `internal/games/rsvpsp` | Rainbow Six Vegas (PSP) accounts, Spark profile records, hosted matches, friends and statistics |
| `internal/state` | Private keys, state files and exclusive tenant locks |
| `internal/capture` | Optional bounded packet recording |
| `tests/` | Black-box tests; `tests/support/quazaltest` is a stock-client harness over UDP, `tests/support/pgtest` a disposable PostgreSQL |

[Components](components.md) maps every Quazal SDK component to its titles and
package. [Services](services/README.md) explains how a title is composed: its
transport, its Rendez-Vous policy and hooks, and a router holding the
protocols it uses.

Shared packages do not import concrete games. Verified transport, ticket,
registration and account primitives are reused with explicit title policy.
TDU's access key/checksum seed and `prudps` registration policy remain separate
from 25 to Life's plain-wrapper/backend policy. Native proxy and peer cryptography
live entirely within the TDU adapter. Sharing Quazal does not make the titles'
gameplay protocols interchangeable.

## Runtime ownership

`QUETZAL_GAMES` selects any combination of `25tolife`, `tdu`, `wcc`, `commandos`,
`snowblind` and `rsvpsp`;
the default stays `25tolife`.
Unknown and duplicate keys fail before tenant state is created. The shared
account store always loads; only enabled adapters load their settings, other
stores and keys. Each tenant owns a separate state lock and principal key.

`app.RunTenants` validates every static UDP listener and lazy `ReservedUDP` range
before binding. It binds all tenant sockets and shared HTTP before invoking
factories or starting services. `NewServices` receives the complete ordered
socket set; titles pass their auth and secure sockets (and 25 to Life its
alternate auth sockets) to `title.Endpoints`. TDU receives auth/secure/master/proxy
sockets and creates two PRUDP services plus one native service using both
app-bound native sockets. Factories do not start background listeners.

Any startup failure closes acquired sockets and services. Cancellation or a
runtime failure stops the whole instance, joins handlers and only then releases
state locks. The app supplies each tenant's capture observer to its transports;
requested capture failures stop service rather than silently dropping evidence.

25 to Life reserves its configured native relay pool only in relay/adaptive
mode. Its historical 30200–30327 pool overlaps TDU's 30200/30201 listeners.
Combined deployments must explicitly choose another pool, such as 30400–30527;
validation rejects conflicts and performs no automatic remapping.

The PRUDP transport supplies endpoint-bound SYN cookies, CONNECT admission,
reliable acknowledgements/retries and bounded reassembly. A fresh challenge and
valid application proof are required to replace an existing connection at a
reused UDP endpoint. Failed proofs leave the active connection intact.

25 to Life uses the plain raw/LZO transport wrapper with backend checksum seed
0xff. Native peer traffic uses a separate checksum seed, sockets and identity.
Ticket and nonce containers retain the SDK's authenticated RC4/HMAC format.
A transport connection alone grants no account authority.

25 to Life account callbacks receive the authenticated peer generation and PID.
Account and profile writes bind to that identity. Rooms and participation are ephemeral and
owned by the exact connection, so another connection using the same PID cannot
remove its room. Searches evaluate typed fields; incoming SQL-like text is never
executed against a database. Unknown methods fail explicitly.

## Persistence

PostgreSQL (`internal/storage/postgres`) is the production store, as in
Tubisoft. It holds:

- **the shared accounts**: one name, password and PID per player in every
  title (`accounts`, `account_records` with each title's profile records,
  `account_sequence`). Each title applies its own name rule at login and
  signup; the store accepts their union, so WCC names with inner spaces exist
  but other titles refuse them. See [accounts](services/accounts.md);
- **each title's state documents** (`tenant_documents`): 25 to Life's
  community and ranking, Snowblind's clans, friends, stats and ranking,
  Rainbow Six Vegas friends and stats, TDU's title data. Documents keep the
  exact bytes each title validates, so the retail-tested game logic is
  unchanged; a title can move to its own tables later;
- **each title's keys** (`tenant_keys`): its service principal key and TDU's
  peer key;
- **news items** (`news_items`): messages of the day and news posts that
  games show, per game key, edited through the [admin API](services/admin.md)
  (25 to Life's message of the day so far). `storage.News` reaches them; with
  `QUETZAL_STORAGE=files` they are kept in memory only.

Titles reach their storage through `storage.Tenant` (named documents, keys
and an exclusive lock). `storage.Dir` keeps the same state in a directory of
private files: 25 to Life at the state root, other titles under
`tenants/<key>/`. It serves tests, development runs with
`QUETZAL_STORAGE=files` (state in `QUETZAL_STATE_DIR`) and the one-time import. In PostgreSQL mode, advisory locks replace the
directory locks. Stores keep their state in memory and commit each change
(a document replace or an account row) before publishing it.

Titles that had their own `accounts.json` before accounts became global merge
into the shared store once at startup (see
[accounts](services/accounts.md#merging-title-accounts)).

Account names, password-derived initial hashes, profiles and contact fields
are private. 25 to Life's `community` document holds friendships, blocks, clan
membership/roles, notices, preferences, statistics and report receipts, and its
`ranking` document the shared Nonladder ranking definition. Each title's random
principal key persists across restarts. With file storage, private files use
mode 0600 and the state directory mode 0700.

Back up the database with `pg_dump`. No runtime data belongs in Git. See
[deployment](deployment.md).

## 25 to Life social and statistics services

The adapter implements the 39 documented title operations in protocol 101,
plus the supported SDK methods listed in the
[coverage inventory](games/25tolife/protocol-inventory.md). Presence and active
room references come from live connections; relationships persist separately.

Statistics combine 15 host-authoritative gathering values and 87 personal
values per player. Receipts detect replay/conflicting reports. Finished rounds
retain bounded, short-lived reporting authority so the host can leave before
the joiner's report arrives. That archive grants no browsing or joining access.
Original scoring formulas remain under investigation.

## 25 to Life native connectivity

Authenticated NAT traversal uses protocol 3/1 and server-initiated 3/2 calls
on each player's existing reliable connection. The transport drains bounded
asynchronous instructions on its normal ticks. Only live, accessible published
room endpoints are admitted; private rooms require membership or invitation.

The native relay is an app-owned auxiliary service. It allocates two virtual
UDP sockets per admitted peer pair. In adaptive mode, a native SYN selecting
the alternate endpoint activates the route. Forced mode also replaces the early
host/participant URL replies, preserving each peer's CID/RVCID and native scheme.
Separate random challenge echoes prove endpoint-dependent NAT mappings before
opaque datagrams can pass.

Room exit removes listings and pending introductions immediately. Active,
fully proved routes have a fixed five-second drain for native leave DATA and
ACKs; no new handshake or mapping is admitted. Shutdown, unproved candidates
and bounded idle expiry close routes immediately. See
[connectivity](games/25tolife/connectivity.md) for limits and remaining tests.

## World Championship Cards services

WCC uses the shared Quazal login, ticket, registration and signup flow with
checksum seed 0x2b and the plain raw/LZO wrapper on UDP 30280/30281. Its title
adds MatchMaking 21 (with Ext 50) for `WCCGathering`, `WackyGathering` and
`ChatGathering` records, plus Health/Monitoring pings 18/1 and 19/1. Gathering
title fields stay opaque; the server validates the SDK base header and rewrites
only the ID, owner and host. Gatherings belong to the exact registering
connection. If the owner disconnects with participants present, they alone can
claim it through 21/36 within 30 seconds; a gathering closes once its last
participant leaves. 11/3 lookups and 3/1 probes are allowed between players
sharing a gathering or toward anyone at a listed one; a lookup also makes
the server send the target a 3/2 probe toward the requester. After 21/36 the
remaining participants receive a 14/1 ownership-change event through the shared
`GameServerCalls` hook, which delivers title-authorized server calls only to
registered named peers. See [WCC notes](games/wcc/analysis.md).

## Rainbow Six Vegas (PSP) services

The PSP title uses the same shared login, ticket and registration flow with
checksum seed 0x1f (US access key) and the plain raw/LZO wrapper on UDP
30380/30381. Its sign-up calls AccountManagement 25/21
(CreateAccountWithCustomData) from a registered guest: the 25/1 fields plus
`AccountInfoPublicData` and `AccountInfoPrivateData` records. The shared
service handles 25/21 only for titles that supply `ValidateAccountData`, and
creates the account and both records in one store write; the reply has no
application fields. The adapter answers the Spark title protocol (60: hosted
matches, statistics, the friends list), Friends (20), MatchMaking 21/18 and
21/39 and NAT 3/3 itself, and logs and refuses other title calls. Friendships
and career statistics persist in the tenant's `friends.json` and `stats.json`.
See [Rainbow Six Vegas notes](games/rsvpsp/analysis.md).

## TDU native services

TDU defaults to physical UDP 30200/30201 for Quazal auth/secure services and
8124/8122 for native master/proxy. Logical ports 9000–9004 travel inside the
encrypted native proxy and create no extra sockets. Protocol 104/1 supplies the
bootstrap IPv4. The master returns both proxy and directory IPv4 addresses; the
proxy performs signed DH and encrypted transport activation. Native transport
ownership is scoped to an observed endpoint and a nonreused connection generation.
Native connection-ID and USERMAP account claims do not independently prove account
ownership.

The directory advertises implemented endpoints. Resource handlers serve network
default XML, a no-pending-awards prize policy and a persistent peer-wrapper key.
SessionMaster owns bounded, expiring session records and reservations. Presence
owns transient positions and density/nearby queries. Both remove transport-owned
state on disconnect; reliable native calls receive separate business and generic
completion datagrams where the retail dispatcher requires them.

TDU-specific secure lookup bridges verified Quazal registrations to live native
session membership, then initiates direct-peer NAT instructions using native
engine endpoints. Generic relay forwarding is not enabled. Protocols 102/103
persist authenticated challenge uploads and reported statistics in the tenant's
atomic title-data store; native claims cannot write that store. Ranking and
resource policies are documented replacement-server choices where the original
algorithm is unknown. Clients retain driving physics and peer gameplay.

Synthetic two-driver UDP tests cover these services together. They do not prove
retail online entry or a completed race. See the
[TDU evidence map](games/tdu/online-map.md),
[session contract](games/tdu/sessionmaster.md),
[peer admission](games/tdu/peer-connectivity.md) and
[title services](games/tdu/title-services.md).

## Project: Snowblind services

Snowblind composes the shared auth/secure endpoint pair with plain PRUDP,
checksum seed 0x02 and an explicit `ImplicitPayloadSize` transport option for
its older SDK. Other adapters keep their existing DATA size field. Eidos
account validation and the persistent bootstrap ranking (`ranking.Store`) are
shared with 25 to Life; each title supplies its own ranking metadata and state
document.
The extracted 25 to Life ranking format remains compatible with existing files.

Snowblind owns BO3Match lobby and BO3Round lifecycles, bounded search predicates,
exact-connection URL authority, social codecs and ranking queries. Its keys,
BO3Stats metadata, friends, clans and report receipts are Snowblind's own
tenant state (in PostgreSQL, or under `tenants/snowblind/` with file storage);
its players use the shared accounts. Clan roles/notices/invitations persist independently from
transient online presence. Durable round/player receipts are the statistics
source of truth: identical replays are idempotent, conflicts fail, and copied
scoreboard rows cannot award another player. See the [stats contract](games/snowblind/stats.md).

Its adaptive relay uses the shared pair engine with a separate default pool,
30800–30927. The adapter authorizes native introductions and URL publication;
the engine proves both mappings and activates forwarding only after an alternate
SYN. Title-specific candidate ordering handles the native address/RVCID cache,
which ignores UDP port. A blocked-direct LAN join, completed relayed round and
populated stats menus are retail-confirmed. Internet NAT remains unverified.
See the [run guide](games/snowblind/running.md).

## Diagnostics and validation

Every title composes the shared auth/secure endpoint pair. SDK wire primitives,
the gathering base reader and StationURL parsing live in `protocol/ddl`;
title body codecs and room policy stay in adapters. Commandos supplies a separate
bootstrap name/password and signup parameter, and opts into shared password
changes. Successful changes persist atomically and revoke earlier tickets and
registered proofs before further RPCs, including cached replies. TTL/TDU retain
their default signup identity, parameter and password-change policy.

Commandos defaults to the plain PRUDP compression wrapper, matching the stock US
bootstrap-login packet captured on 2026-11-23. `raw` and `rc4` remain research
overrides. There is no payload auto-detection or fallback. Ticket proof remains
mandatory in each mode. Two stock LAN clients completed account startup and
match entry, including blocked-direct relay fallback and a same-IP relay join.
Full rounds and Internet NAT coverage remain open; see the
[run guide](games/commandos/running.md).

JSON logs follow [logging](logging.md): one info line per event, with client
addresses and account names. Packet-by-packet metadata uses debug logging; raw backend recording is disabled unless a capture directory is set.
`/healthz` reports all enabled tenants, modes and bound UDP endpoints without
account fields. Each handler is mounted under `/games/{key}/`; 25 to Life also
retains `/TTL/` and `/connectivity` for original retail routing and relay counters.
A single tenant keeps its legacy root HTTP mount. TDU's
`/games/tdu/connectivity` reports session/player counts and its experimental
validation status without exposing identities or positions. Health reports
listening services, not successful retail gameplay.

Multi-tenant captures use a recorder subdirectory per tenant; a single tenant
keeps the legacy capture directory itself. Enabled captures are bounded and
private, and capture write failures stop the service rather than silently losing
a requested recording.

Tests check protocol properties, authority, persistence and independently
recovered fixtures. The game notes distinguish implemented, statically inferred
and confirmed-in-game behavior. Passing codec tests alone does not establish
retail support.
