# Rendez-Vous core

`internal/service/rendezvous` is the part of the Quazal SDK's server that
every title shares. Each tenant runs it as two roles, built by
`NewEndpoints` and `title.Endpoints`. All titles share one account store and
its ticket book (`TicketsFor`), so a password change in any title revokes the
account's tickets and proofs in every title. Every title's secure server also
drops the account's registrations (the title's disconnect hook runs, as on a
real disconnect) and sends it no more server calls or probes. Each title
seals tickets with its own principal key, so no title accepts another's.

## Authentication server (role `Auth`)

| Call | Behaviour |
| --- | --- |
| 10/1 Login | Accepts the signup principal or a named account. Returns the PID, a password proof sealed with the account key and the secure server's StationURL (PID 2). Unknown accounts fail. |
| 10/3 RequestTicket | Issues a ticket for the logged-in PID to the secure server only. Tickets expire after 15 minutes (`TicketTTL`). Each title holds at most 65,536 live tickets in the shared book, so one title cannot use up the others' capacity. |

Alternate auth sockets (25 to Life's `ttl1`–`ttl3`) share this role.

## Secure server (role `Secure`)

CONNECT must carry a ticket this tenant issued, at the account's current
credential version. A ticket's challenge nonce can be reused only from the
same connection, and at most 64 connections can use one ticket. A repeated
CONNECT with the same payload gets the same reply.

| Call | Behaviour |
| --- | --- |
| 11/1 Register | Assigns a connection ID unique among live peers. Returns the StationURL the server observed for the client: scheme from `RegisteredURLScheme` (`prudps` for TDU), plus `PID`, `CID` and `sid`. With `SingleRegistration`, retires the account's older connections once the new one registers. |
| 11/3 RequestURLs | Asks the title (`GameConnectionURLs`) for a target's URLs. |
| 25/1, 25/21 Signup | From a registered guest only. 25/21 adds public and private account data, which the title's schema (`ValidateAccountData`) must accept. |
| 25/4 ChangePassword | Only with `EnablePasswordChange`. Persists the new hash and revokes the account's tickets and proofs under the ticket lock. Its live registrations are dropped. |
| 25/12, 25/13 | Contact and account data updates for registered named accounts (25/13 needs a schema). |
| 25/17 SetStatus | Records the status and calls `GameStatus`. |
| 3/1 RequestProbeInitiation | Asks the title (`GameProbe`) which live peers may be told to probe the caller. Queues a 3/2 server call to each, with a bounded backlog. |

Any other call is a title RPC. It needs registration and ticket proof, and a
guest additionally needs `AllowGuestGameRPC` (the router's `AllowGuest`).
Replies are cached per connection and call ID, the last 128 calls. A
retransmitted call gets the cached reply, and a reused call ID with
different arguments fails.

## Server-initiated calls

The transport drains `DrainOutbound` after each inbound message and on idle
ticks. That queue carries 3/2 probes from 3/1, title probe instructions
(`GameProbeInstructions`, such as relay introductions and 25 to Life's
host-migration probes) and title server calls (`GameServerCalls`, such as
14/1 notifications). Each goes only to a live, ticket-proven, registered
named peer. Probe replies are matched to the probe that was sent; other
replies are ignored.

## Hooks

| Hook | Called when |
| --- | --- |
| `GameRegistered(peer, pid, url)` | a named account registers (11/1) |
| `GameDisconnect(peer, pid)` | a registered named connection ends, is retired or loses its registration |
| `GameStatus(peer, pid, status)` | 25/17 |
| `GameProbe`, `GameConnectionURLs` | 3/1 and 11/3, to authorize the target |
| `GameProbeInstructions`, `GameServerCalls` | the outbound queue is drained |

Hooks run with the role's lock held. They must not call back into the
service.
