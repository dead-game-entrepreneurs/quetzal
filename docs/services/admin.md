# Admin API

`/api/admin/v1` on the loopback stats listener (`QUETZAL_STATS_BIND`, default
`127.0.0.1`, and `QUETZAL_STATS_PORT`, default 18130, beside `/healthz` and
the [stats document](stats.md)) is the revival admin API that Revival Hub
uses to manage every revival service from one site. [The admin API](../admin-api.md)
is the shared contract, copied verbatim from revival-infra. Version 1 covers
news; Quetzal implements it for 25 to Life's
[message of the day](../games/25tolife/rankings.md#message-of-the-day). The
public HTTP listener (`QUETZAL_HTTP_PORT`) answers 404 for every path under
`/api/`. Never route the stats listener through a public web server location.

## Token and actor

The API is off unless `QUETZAL_ADMIN_TOKEN_FILE` names a file holding the
bearer token: at least 32 characters once surrounding whitespace is trimmed.
Quetzal reads it at startup (a missing or short file stops it with a
configuration error), keeps only its SHA-256 and compares in constant time;
changing the token takes a restart. Without the setting, every path under
`/api/admin/v1` answers 404 with the contract's error body. A missing or wrong
`Authorization: Bearer` token answers 401. Writes (`PUT`, `POST`, `DELETE`)
need `X-Revival-Actor`, the hub account making the change (up to 254
characters, no control characters), or answer 400; it is stored with the item
as `updated_by`. [Deployment](../deployment.md#admin-api) shows how to create
the token file.

Every write logs `admin change` at `info` with `actor`, `game`, `feature`,
`action` (`put`, `create` or `delete`) and `id`, never the message text. Reads
are not logged.

## How Quetzal builds it

`internal/admin` ([`admin.go`](../../internal/admin/admin.go)) owns the
routes, the token and actor checks, the 64 KiB body limit, strict JSON (an
unknown field is 400), the error bodies and the log line. It normalizes a
body before the title sees it: `\r\n` becomes `\n` and surrounding whitespace
is trimmed. It knows nothing about any game. Each title contributes features
through `game.Definition.Admin` (`admin.Features`); `internal/app` builds the
list from the enabled titles in `QUETZAL_GAMES` order, named as in the stats
document, and `GET /capabilities` lists only titles with at least one feature.

A title's module implements `admin.News`: the descriptor, its rules (a
rejected value is `*admin.Invalid`, answered 422 with `field` and a message
shown to the admin), the list order and how the game reads the items. Items
live in PostgreSQL's `news_items` table (game key, id, locale, optional
published date, body, `updated_at`, `updated_by`) through `storage.News`, so
any title can use the same table: a message of the day uses the locale key as
its id, posts their own ids. With `QUETZAL_STORAGE=files` the items are kept in
memory only. There are no file-based news stores.

| Title | Feature | Module |
| --- | --- | --- |
| 25 to Life | `news`, kind `motd`: `default` and five locales, 1024 bytes, read on every `101/38` request | [`internal/games/ttl25/motd.go`](../../internal/games/ttl25/motd.go) |

To add a feature to another title, implement it in the title's package, set
it in that title's `game.Definition.Admin`, and document it in the title's
notes.

## Tests

[`tests/admin`](../../tests/admin/admin_test.go) runs 25 to Life and a title
without features on the real listeners. It compares `GET /capabilities` with
the contract's example, edits the message of the day through the API while a
player signed in over UDP reads it with `101/38` (locale, then `default`, then
the built-in welcome, with each edit applied on the next request), and checks
422s, 404s, 405, deletes, the token and actor rules, the API being off without
a token, and that message text never reaches the logs.
[`internal/admin`](../../internal/admin/admin_test.go) covers routing and
error bodies, [`tests/storage`](../../tests/storage/postgres_test.go) the
PostgreSQL table, and `scripts/compose-smoke` the read-only token mount in the
real stack.
