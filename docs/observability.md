# Hosted connection and matchmaking diagnostics

`QUETZAL_LOG_LEVEL=debug` enables packet metadata and per-room search details.
Connection lifecycle, sign-in, room lifecycle and search summaries are emitted
at info level. [Logging](logging.md) defines the levels and field names.
Configure the level in the hosted `.env` and recreate the service to apply.

```sh
docker compose logs -f --no-log-prefix --tail=100 quetzal
docker compose logs --since=30m --no-log-prefix quetzal |
  jq 'select(.game == "25tolife" and (.msg | startswith("matchmaking")))'
```

Correlate `game`, `local_port`, `conn`, `pid` (or `user`) and `call_id`.
Connection IDs are scoped to a transport listener and reset on process restart.
The `ready` event marks the start of a runtime. Passwords, profiles, room names,
free-text queries and raw StationURLs are not added to these diagnostic events.

| Event | Useful fields |
| --- | --- |
| `connection opened` | `conn`, `ip`, `port`, `local_port` and stream IDs |
| `connection refused` | Endpoint and handshake rejection reason (warn) |
| `connection closed` | Exact reason: peer exit, idle timeout, fragment timeout, exhausted retries, replacement or shutdown; `duration_ms`, pending/buffered counts |
| `login accepted` / `rejected` | Auth server: PID and guest flag, or the typed name and reason |
| `ticket accepted` | Secure server: PID, `user` and guest flag |
| `session closed` | Server-side retirement (replaced registration, revoked credentials); transport closes are debug |
| `rpc completed` / `rejected` | Role, PID, protocol/method, call ID and rejection reason; completed is debug, rejected is warn |
| `matchmaking room registered` / `removed` | `room`, its type, owner PID/connection, settings, published endpoint flag and removal reason |
| `matchmaking participant joined` / `left` | Caller, room and updated backend member count |
| `matchmaking participation rejected` | Room missing, full, private without invitation or duplicate account connection |
| `matchmaking room updated` | Host-reported state and player/settings snapshot; debug level |
| `matchmaking search completed` | Normalized filters, total/matched rooms, returned room IDs and per-filter exclusion counts |
| `matchmaking browse candidate` | Room metadata and mismatched filter names; debug, capped at 32 candidates per search |
| `matchmaking search rejected` | Request/call identity, bounded size, query fingerprint and parsing reason |

Search fingerprints and level-name hashes correlate repeated requests without
logging arbitrary client text. Numeric game options and private/ranked flags
remain readable. Exclusion counts can overlap when one room fails several
filters. Search summaries describe backend replies; native peer connection and
client UI acceptance must be checked separately. The `relay`
events record candidate allocation, activation, mapping proofs, traffic and
cleanup; an offered candidate alone does not establish that traffic was relayed.

The 25 to Life map-filtered browse builder can place `TTLSessions.levelName`
before `Gatherings.type`. These equality clauses are accepted in either order,
while retaining the required exact TTLSession type, field allowlist, duplicate
checks and typed values. This is a bounded parser, not execution of client SQL.

Raw private recordings are controlled separately by `QUETZAL_CAPTURE_DIR`.
They retain full backend payloads and rotate at 16 MiB with three backups per
tenant. They may contain credentials/profile data and must stay outside Git.
Use [deployment notes](deployment.md) for locations and retention details.
