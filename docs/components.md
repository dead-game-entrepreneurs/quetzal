# Quazal components

Every title Quetzal serves is built on the same Quazal Rendez-Vous SDK. This
page lists the SDK's common components. For each one it says what the
component is, which titles use it and where Quetzal implements it.

Title keys: `25tolife` (25 to Life), `tdu` (Test Drive Unlimited), `wcc`
(World Championship Cards), `commandos` (Commandos Strike Force),
`snowblind` (Project: Snowblind), `rsvpsp` (Rainbow Six Vegas PSP). "All"
means all six.

Public references are the Kinnay NintendoClients wiki pages
[PRUDP](https://github.com/kinnay/NintendoClients/wiki/PRUDP-Protocol),
[RMC](https://github.com/kinnay/NintendoClients/wiki/RMC-Protocol),
[NEX common types](https://github.com/kinnay/NintendoClients/wiki/NEX-Common-Types),
[Kerberos](https://github.com/kinnay/NintendoClients/wiki/Kerberos-Authentication)
and the [protocol list](https://github.com/kinnay/NintendoClients/wiki/NEX-Protocols).
Those pages describe Nintendo's NEX, a later fork of the same library. These
PS2 and PSP titles use the original Quazal library, so the per-title docs
under [games](games/) record where the two differ. Each title's own
behaviour comes from its disc, and those docs cite the addresses.

## Layout

```
internal/protocol/prudp       PRUDP transport
internal/protocol/rmc         RMC framing and result codes
internal/protocol/ddl         DDL encoding, AnyDataHolder, Gathering, StationURL
internal/protocol/kerberos    password keys, tickets, secure CONNECT proofs
internal/storage              storage.Tenant: a title's documents, keys and lock
internal/storage/accounts     the shared accounts, name rules, account data
internal/storage/postgres     PostgreSQL schema, advisory locks, state import
internal/storage/jsonfile     atomic private state files
internal/service              Router: a title's protocols by protocol/method
internal/service/rendezvous   auth + secure servers (protocols 10, 11, 25, 3)
internal/service/health       Health 18 / Monitoring 19
internal/service/ranking      the bootstrap Ranking gathering
internal/service/peerrelay    native peer relay (Quetzal addition)
internal/title                composes a title: transport + core + router
internal/games/<package>      one package per title (25tolife is ttl25): its quirks only
```

Read [services](services/README.md) to see how a title composes these.

## Transport

| Component | What it is | Titles | Where |
| --- | --- | --- | --- |
| PRUDP framing | The original Quazal ("v0") UDP header: source and destination stream ports, type and flags in one byte (`flags << 3 \| type`), session ID, signature, sequence, optional connection signature (SYN/CONNECT) and fragment ID (DATA). Packet types are SYN, CONNECT, DATA, DISCONNECT, PING and USER. The v1 header (magic `EA D0`, HMAC signatures) and PRUDP Lite are Nintendo formats that these titles never send. | All | `protocol/prudp` |
| Checksum | One trailing byte: the access key's byte sum (the "checksum seed"), plus the bytes of the packet's 32-bit word sum, plus any trailing bytes. Each title has its own seed (`25tolife` 0xff, `tdu` 0xbe, `wcc` 0x2b, `commandos` 0xa6, `snowblind` 0x02, `rsvpsp` 0x1f). | All | `protocol/prudp`; seeds in each `games/<key>` |
| Connection signatures | The server's SYN reply carries an HMAC-MD5 cookie over the client's endpoint. CONNECT must echo it, which makes it a SYN cookie. A fresh challenge and a valid proof are required to replace a live connection at the same endpoint. | All | `protocol/prudp` |
| Reliability | Acknowledgements, retransmission, per-connection sequence numbers, fragmentation and reassembly, keepalive PINGs and three-way DISCONNECT. 25 to Life, WCC and RSV need retail-sized retry budgets (`title.Retail`). | All | `protocol/prudp`, `title` |
| Payload wrapper and compression | A selector byte before each payload: 0 is plain and 1 is LZO1X. Quetzal decodes LZO and always sends selector 0. NEX uses zlib instead; this SDK uses LZO. Snowblind's older SDK also drops the DATA size field (`ImplicitPayloadSize`). | All except raw-mode research runs | `protocol/prudp` (`PlainPayload`, `RawPayload`) |
| Payload encryption | RC4 with the default key `CD&ML`, applied over the wrapper. TDU uses it on both endpoints. Commandos and Snowblind can be switched to it (`rc4` payload mode) for research. 25 to Life, WCC and RSV never enable it. | `tdu`; optional for `commandos`, `snowblind` | `protocol/prudp` |
| USER datagrams | Connectionless, checksummed USER packets that answer a title's public-endpoint probe. | `tdu` (natprobe), `rsvpsp` (public-URL probe) | `protocol/prudp` hook; handlers in `games/tdu/natprobe`, `games/rsvpsp/publicurl.go` |

## Encoding

| Component | What it is | Titles | Where |
| --- | --- | --- | --- |
| RMC | A request is a u32 size, the protocol ID with 0x80 set, a call ID, a method ID and arguments. A success reply carries the call ID and `method \| 0x8000`; a failure carries an error code with the high bit set. No title needs extended (0x7F) protocol IDs. | All | `protocol/rmc` |
| DDL primitives | Little-endian integers, bool, String (u16 length including the NUL), Buffer (u32 length) and List (u32 count). These titles predate NEX 3.5, so structures have no version header. PIDs are u32. | All | `protocol/ddl` |
| AnyDataHolder | A type-name String, then a Buffer holding the serialized record. Quetzal keeps the body opaque: titles decode their own records, and account data is stored byte-for-byte. RSV's Spark records write the empty String as `00 00`; `games/rsvpsp/codec.go` keeps that quirk. | All | `protocol/ddl` |
| Gathering | The MatchMaking base record: ID, owner, host, participant limits, policy, flags, state and description. Each title wraps it in its own record. | `25tolife`, `wcc`, `commandos`, `snowblind`, `rsvpsp` | `protocol/ddl`; title records in `games/<key>` |
| StationURL | A `prudp:/` or `prudps:/` URL with fields such as `address`, `port`, `PID`, `CID`, `RVCID`, `sid`, `stream` and `type`. Quetzal parses URLs with strict bounds and never trusts a client-claimed address or PID. Registration returns the endpoint the server observed, and `WithRVCID` adds the rendezvous identity that native probes group by. | All | `protocol/ddl` |

## Authentication

| Component | What it is | Titles | Where |
| --- | --- | --- | --- |
| Password keys | Signup stores the "initial hash": 65000 MD5 rounds over the password. Login extends it with `pid % 1024` more rounds, giving the account's Kerberos key. Raw passwords never reach Quetzal. | All | `protocol/kerberos` |
| Tickets | TicketGranting 10/3 issues a ticket sealed with the account key. It holds a fresh session key, the target PID and an inner ticket sealed with the server principal key. Both containers are RC4 plus HMAC-MD5. Tickets live 15 minutes. They are bound to the account's credential version, and a password change revokes them. | All | `protocol/kerberos`; issuing and checking in `service/rendezvous` (`Tickets`) |
| Secure CONNECT | The CONNECT payload to the secure server is the ticket plus a challenge sealed with the session key (PID, connection ID, check value). The reply proves the session key with check value + 1. A nonce can be reused only from the same connection. | All | `protocol/kerberos`, `service/rendezvous` |
| Authentication server | Login 10/1 returns the PID, a password proof and the secure server's StationURL. Each tenant has its own random principal key (`principal.key`). | All; 25 to Life also has three alternate auth endpoints | `service/rendezvous` (role `Auth`), `title.Endpoints` |
| Secure server | Accepts ticket-proven connections and registration (11/1). The server PID is 2. It owns the per-connection reply cache, the identity bound to each title RPC and server-initiated calls. | All | `service/rendezvous` (role `Secure`) |
| Signup principal | Signup runs from a registered guest: the SDK `guest` principal (PID 100), or Commandos' own `**CuentaCrearCSFv1**` with signup parameter 0. | All | `service/rendezvous` (`SignupPolicy`) |
| Accounts | One account per player across every title: name, PID (from 1000), initial hash and contact, plus each title's public/private account data records. Each title applies its own name rule (WCC allows inner spaces). | All | `storage/accounts` (shared store at the state root) |

## Protocol services

Protocol numbers follow the SDK. Every title answers 10 and 11/1 and
uses 25 for signup. The other rows list the titles that use the protocol.

| ID | Protocol | What Quetzal implements | Titles | Where |
| --- | --- | --- | --- | --- |
| 10 | Ticket Granting | Login 10/1 and ticket 10/3 | All | `service/rendezvous` |
| 11 | Secure Connection | 11/1 registration. 11/3 connection URLs, with the title deciding who may look up whom. 11/2 bridges native session members to registrations (TDU only). | All; 11/3: `25tolife`, `wcc`, `snowblind`, `tdu`; 11/2: `tdu` | `service/rendezvous`; 11/2 in `games/tdu/connectivity` |
| 25 | Account Management | 25/1 signup; 25/21 signup with account data; 25/13 account data and 25/12 contact (for titles with a data schema); 25/17 status; 25/4 password change | Signup: all. Data schema: `25tolife` and `snowblind` (Eidos, `accounts.ValidateEidos`), `rsvpsp` (Spark). Password change: `commandos` | `service/rendezvous`; schemas in `storage/accounts` and `games/rsvpsp` |
| 3 | NAT Traversal | 3/1 asks the target's live connection to probe the caller; 3/2 is the server's call to the target. The title decides which peers may introduce each other. RSV answers its own 3/3. | `25tolife`, `wcc`, `commandos`, `snowblind`, `tdu`; 3/3: `rsvpsp` | `service/rendezvous`; policies in each game |
| 14 | Notification events | Server-to-client 14/1 events, sent only to registered named peers | `wcc` (ownership change), `rsvpsp` (match and friend events) | `service/rendezvous` (`GameServerCalls`); events in each game |
| 18, 19 | Health, Monitoring | PingDaemon 18/1 and 19/1; guests allowed | `wcc` | `service/health` |
| 20 | Friends | The friends list, requests and presence | `rsvpsp`, `tdu` (read-only roster) | `games/rsvpsp/friends.go`, `games/tdu/social` |
| 21 | Match Making | Gathering register, update, participate, search, URLs and reports. Each title has its own gathering records and room rules. | `25tolife`, `wcc`, `commandos`, `snowblind`, `rsvpsp` (21/18, 21/39) | `games/<key>`; base codec in `protocol/ddl` |
| 21 (Ranking) | Ranking gathering | The one persistent bootstrap Ranking record: created through 21/1, found through 21/18, with empty invitations for 21/24 | `25tolife` (Nonladder), `snowblind` (BO3Stats) | `service/ranking` |
| 50 | Match Making Ext | Participant lists and extension queries | `25tolife`, `wcc`, `commandos` (50/2), `snowblind` | `games/<key>` |
| 26 | Competition | Competition lists and round registration (25 to Life also reads the list through 15/1) | `25tolife`, `snowblind` | `games/ttl25`, `games/snowblind` |
| 23, 24, 27 | Messaging, Persistent Store, Message Delivery | Not used by any supported title. 25 to Life's messages travel in its title protocol 101. | — | — |
| 60 | Spark | Hosted matches, career statistics and the friends list | `rsvpsp` | `games/rsvpsp` |
| 101–104 | Title protocols | `25tolife` 101: Eidos friends, clans, statistics and messages. `snowblind` 101: BO3Stats; 102: clans; 103: friends. `tdu` 102: challenges; 103: event statistics; 104/1: bootstrap address. | as listed | `games/<key>` |

Calls a title does not route are refused with a generic RMC failure. The
log records them as `unsupported rpc` with the router's `service`, the
protocol, method, PID and argument size (`service.Router`).

## Quetzal additions

| Component | What it is | Titles | Where |
| --- | --- | --- | --- |
| Native peer relay | A per-pair UDP relay for players who cannot reach each other directly. It proves both endpoint mappings and switches on after an alternate SYN in adaptive mode. | `25tolife`, `commandos`, `snowblind` | `service/peerrelay`; candidate policy in each game |
| TDU native services | TDU's own encrypted master/proxy transport and its native SessionMaster, presence and directory services | `tdu` | `games/tdu/*` |
| Title state | Each title's documents, keys and lock (`storage.Tenant`), committed before state is published in memory: PostgreSQL in production, or with `QUETZAL_STORAGE=files` atomic private (0600) files in the title's state directory (documents as `.json`, keys as `.key`, plus a `.lock` file) | All | `storage`, `storage/postgres`, `storage/jsonfile` |
| Stats document | `GET /api/v1/stats`: players online and open lobbies per title, with game type, map and settings but no names or addresses ([stats](services/stats.md)) | All | `app/stats.go`; each game's `online.go` |
| Routing goldens | Black-box tests that record which service answers every protocol and method, per title | All | `tests/games/<package>`, `tests/support/quazaltest` |
