# Peer relay

`internal/service/peerrelay` is Quetzal's addition for players who cannot
reach each other directly (CGNAT, blocked UDP). It is an app-owned auxiliary
service with a lazily bound UDP pool.

- **Modes**: `direct` (no relay), `adaptive` (offer a relay candidate next to
  the direct one and forward only after the client picks it with a native
  SYN), and `relay` (forced: rewrite peer URLs to relay endpoints).
- **Pairs**: each admitted peer pair gets two virtual sockets. Random
  challenge echoes prove both endpoint mappings before any datagram is
  forwarded. Leaving a room drains a proven route for five seconds;
  unproven candidates and shutdown close routes immediately.
- **Title policy**: the title decides who may be introduced to whom, the
  order of candidates and how URLs are published. The relay never grants
  account or room authority. 25 to Life, Commandos and Snowblind use it, each
  with its own default pool.

Configuration: `QUETZAL_RELAY_*` for 25 to Life, and
`QUETZAL_<TITLE>_RELAY_*` through `title.Config` for Commandos and Snowblind.
`app.ValidateTenants` rejects overlapping pools and listeners. See
[25 to Life connectivity](../games/25tolife/connectivity.md) for the protocol
detail and the limits that remain.
