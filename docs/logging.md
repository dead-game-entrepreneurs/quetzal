# Logging

Quetzal writes structured JSON logs (`log/slog`) to stdout. The default level is
meant to stay on in production and still be enough to investigate a player's
report: who connected, from where, what they did and why it ended. Packet-level
detail is one setting away.

`QUETZAL_LOG_LEVEL` selects `debug`, `info` (default), `warn` or `error`.

Logs contain client IP addresses and account names. Treat them like the
database and keep them private. Passwords and password hashes, RMC arguments,
message text, profile fields, keys and tickets are never logged at any level.
`QUETZAL_CAPTURE_DIR` is separate: it records full payloads for protocol
research and can hold credentials ([observability](observability.md)).

## Levels

| Level | Use it for |
| --- | --- |
| `error` | A service failed or stopped: invalid configuration, a failed import, a storage write that lost game state. |
| `warn` | Something an operator should look at: a refused transport handshake, a malformed or unsupported RPC, a rejected room update, relay allocation failure, accounts renamed or merged at startup. |
| `info` | One line per meaningful event (below). Never one per packet or per routine RPC. |
| `debug` | Packet flows: every UDP datagram (`udp packet`), every completed RPC (`rpc completed`), refusals already logged at `info` (`rpc rejected`), PRUDP keepalives and fragmentation, connectionless USER traffic, station registration, room updates, browse candidates, relay traffic summaries, TDU native transport frames. |

Events logged at `info`:

- Startup: `ready` with each game, its status and UDP listeners; account merging into the shared store; `stopped`.
- Connections: `connection opened` and `connection closed` (`reason`, `duration_ms`) for every PRUDP connection. A refused handshake is `connection refused` at `warn`.
- Accounts: `login accepted` and `login rejected` (`user` as the client typed it, `reason`) on the authentication server; `ticket accepted` when a player reaches the secure server; `account created` and `account refused` (`reason`); `password changed`; `session closed` when the server retires a connection (a fresh registration replaced it, or a password change revoked it). A wrong password is not visible at login: the client fails to open the ticket and the secure connection never arrives.
- Matchmaking: `matchmaking room registered` and `removed` (`room`, `reason`), `matchmaking participant joined` and `left`, `matchmaking host migrated`, `matchmaking match started`, `matchmaking search completed`; rejected joins and updates at `warn`.
- Statistics and social: stats and match reports saved; friend requests; game-specific records.
- NAT and relay: probe instructions queued and acknowledged; `relay candidate`, `relay activated`, `relay mapping proved`, `relay released`.
- HTTP: `patch check` and `http unhandled` for the games' patch endpoints.

## Fields

Use these keys consistently, so one player's session can be filtered end to end.

| Key | Meaning |
| --- | --- |
| `game` | game key (every runtime line) |
| `conn` | ID of a PRUDP connection, unique per listener until restart; every line about that connection carries it |
| `ip`, `port` | client address (other ports get their own keys: `local_port`, `port_a`, `port_b`) |
| `local_port` | the server listener the connection arrived on |
| `pid` | the shared player ID |
| `user` | account name; added automatically to every line that carries `pid`, or the name as typed on refusals |
| `role` | `auth` or `secure` server |
| `cid` | connection ID the secure server assigned at registration |
| `room` | gathering ID |
| `protocol`, `method`, `call_id` | the RMC call |
| `service` | which router refused an unsupported call |
| `reason` | why something was refused or closed |
| `duration_ms` | how long a connection lasted |
| `err` | an error value |

The message (`msg`) is a short lower-case event name, such as `login accepted`
or `matchmaking room removed`; details go in fields, not in the message. The
same event has the same name in every game.

Services log through the logger their title was built with, which carries
`game`. Pass `prudp.Peer.LogFields()` for a connection's `conn`, `ip`, `port`
and `local_port`, and `pid` for the player: the root logger's handler
(`app.WithUsers`) looks up the account name and adds `user`.

## Reading logs

```sh
bin/quetzal logs -f --no-log-prefix --tail=100 quetzal
bin/quetzal logs --since=1h --no-log-prefix quetzal | jq 'select(.user == "Example")'
bin/quetzal logs --since=1h --no-log-prefix quetzal | jq 'select(.ip == "203.0.113.7")'
```

On a plain Compose install use `docker compose logs` in place of `bin/quetzal logs`.
