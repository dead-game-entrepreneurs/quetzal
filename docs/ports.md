# Ports and packet identification

Unlike Tubisoft's slot layout, Quetzal's game ports are the ones each retail
client has built in: the authentication port is in the disc's backend settings,
and the secure port comes from the server's reply. They cannot be renumbered
for the stock clients, so this page records them and keeps the configurable
ranges (relay pools, HTTP, PostgreSQL) clear of them and of the operator's other
services. Startup validation rejects any overlap between enabled games.

## Layout

| Range | Protocol | Use |
| --- | --- | --- |
| Per-game ports below | UDP | Quazal authentication and secure servers, TDU's native transport |
| Per-game relay pools below | UDP | the [peer relay](services/peerrelay.md), 128 ports per game that uses it |
| 8082 | TCP | HTTP: `/healthz`, the patch endpoints and per-game diagnostics under `/games/<key>/` (`QUETZAL_HTTP_PORT`). Put the patch paths behind the web server that owns port 80 |
| 18130 | TCP, loopback | HTTP: `/healthz`, the public stats document `/api/v1/stats` ([stats API](stats-api.md)) and the token-protected admin API `/api/admin/v1` ([admin API](admin-api.md)). Never publish it through a public web server location (`QUETZAL_STATS_BIND`, `QUETZAL_STATS_PORT`; port `0` turns it off) |
| 55441 | TCP, loopback only | The bundled PostgreSQL (Compose `postgres` profile, `QUETZAL_PG_PORT`); unused with an [external database](deployment.md#using-an-external-postgresql), such as a shared server on 55430 |

| Game | Authentication | Secure | Other UDP | Relay pool | Port settings |
| --- | --- | --- | --- | --- | --- |
| `25tolife` | 30120 | 30121 | alternate authentication 10100, 10105, 10110 (`ttl1`-`ttl3`) | 30200-30327 | `QUETZAL_RELAY_FIRST_PORT`, `_LAST_PORT` |
| `snowblind` | 13015 | 13016 | — | 30800-30927 | `QUETZAL_SNOWBLIND_AUTH_PORT`, `_SECURE_PORT`, `_RELAY_FIRST_PORT`, `_RELAY_LAST_PORT` |
| `wcc` | 30280 | 30281 | — | none | fixed |
| `commandos` | 30060 | 30061 | — | 30600-30727 | `QUETZAL_COMMANDOS_AUTH_PORT`, `_SECURE_PORT`, `_RELAY_FIRST_PORT`, `_RELAY_LAST_PORT` |
| `tdu` | 30200 | 30201 | native master 8124, proxy 8122 | none | `QUETZAL_TDU_AUTH_PORT`, `_SECURE_PORT`, `_MASTER_PORT`, `_PROXY_PORT` |
| `rsvpsp` | 30380 | 30381 | — | none | fixed |

25 to Life's default relay pool contains TDU's 30200 and 30201 and WCC's 30280
and 30281. When running them together, move it, for example to
`QUETZAL_RELAY_FIRST_PORT=30400` and `QUETZAL_RELAY_LAST_PORT=30527` (as racknerd
and the CI smoke test do). TDU's logical service ports 9000-9004 travel inside
its native tunnel and are not firewall ports. Changing a game's authentication
port also needs a client that asks for it; the overrides exist for LAN tests
and research builds. A relay pool is reserved only while that game's relay mode
is `relay` or `adaptive`.

Add a new game's ports here, to the README's table, `.env.example` and
`compose.yaml`, and to the UDP port check in `scripts/compose-smoke`.

## Other services on the same host

Known neighbours from the operator's other projects (defaults): Tubisoft uses
30000-30099 (TCP and UDP control blocks, 10 per title) and 32000-32599 (UDP
relay pools), angelware 3074, 3075, 2273-2274 and a relay pool at 20000-20199,
rei-nation 3658-3659, 9999 and 18040-18073 with a relay pool at 20000-20255,
frankie-dettori 31200. Quetzal's 30060-30061 numerically sits inside
Tubisoft's control range without colliding with an assigned Tubisoft slot
(slot 6 would start at 30060, so keep Tubisoft below it or give each its own
address). When two services must share an IP and a port, give each its own
address.

## Telling Quetzal's traffic apart

| Traffic | Where | How to recognize it |
| --- | --- | --- |
| PRUDP (Quazal reliable UDP) | authentication and secure ports | v0 header: source and destination bytes whose high nibble is the stream type (3 for RMC, so `0x3?`), a type/flags byte (type in the low 3 bits: SYN, CONNECT, DATA, DISCONNECT, PING, USER, ACK), a session byte, a 32-bit signature, a 16-bit sequence, then a connection signature on SYN/CONNECT or a fragment byte on DATA; a trailing checksum byte seeded per game. `internal/protocol/prudp` implements it |
| RMC calls | inside PRUDP DATA | the DATA payload is unwrapped per the title's payload mode: `raw` carries the RMC record directly; `plain` (the default for most titles) starts with a selector byte, 0 before an uncompressed record and 1 before LZO1X-compressed data; `rc4` is the plain wrapper encrypted with RC4 under the SDK default key. The record is then a u32 length, a protocol byte (top bit set on requests), call ID and method ID ([components](components.md)) |
| Relayed peer traffic | relay pools | the games' own peer packets, forwarded unchanged between the two proved endpoints |
| TDU native transport | 8124, 8122 | Eden/edNet frames, encrypted per session ([TDU transport](games/tdu/transport.md)) |
| HTTP | 8082 | plain HTTP from the web server's proxy |
