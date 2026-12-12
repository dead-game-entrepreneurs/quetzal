# Revival admin API, version 1

Every game service can serve one admin API so Revival Hub (the private
accounts and admin site) can manage all of them from one interface. Version 1
covers **news**: messages of the day and news posts that games show. Later
features (player lookup, bans, linking game accounts) are added as new
`features` entries on the same API, so the hub learns them from
`/capabilities` instead of carrying code for each service.

Copy this file verbatim into each repo that serves it (`docs/admin-api.md`)
and test responses against the examples here.

## Transport

- Base path `/api/admin/v1` on the service's **loopback** listener (the one
  serving `/api/v1/stats` and `/healthz`). Never route it through nginx or
  any public listener.
- JSON in and out, `Content-Type: application/json`, `Cache-Control:
  no-store`. Request bodies are at most 64 KiB.
- **Token:** every request carries `Authorization: Bearer <token>`. The
  service reads the token from `<PREFIX>_ADMIN_TOKEN_FILE` (at least 32
  characters, surrounding whitespace trimmed) and compares in constant time.
  Without that setting the API is off and every path under the base answers
  `404`. A wrong or missing token answers `401`.
- **Actor:** writes (`POST`, `PUT`, `DELETE`) must carry `X-Revival-Actor`,
  the hub account making the change (its e-mail address, up to 254
  characters); missing, `400`. The service logs every write at `info` as
  `msg: "admin change"` with `actor`, `game`, `feature`, `action` and `id`,
  stores the actor with the item (`updated_by`), and never logs message text.

## Errors

Any non-2xx answer has this body:

```json
{ "error": { "code": "invalid", "message": "The headline is 23 characters; this game shows 20.", "field": "body" } }
```

| Status | `code` | When |
| --- | --- | --- |
| 400 | `bad_request` | Malformed JSON, unknown fields, missing actor |
| 401 | `unauthorized` | Token missing or wrong |
| 404 | `not_found` | Unknown game, feature or item; or the API is off |
| 405 | `not_allowed` | The feature does not support this call (such as `POST` on a message of the day) |
| 422 | `invalid` | The game's rules reject the value; `field` names it and `message` is shown to the admin as is |

## `GET /api/admin/v1/capabilities`

```json
{
  "schema": "revival-admin/v1",
  "service": "quetzal",
  "games": [
    {
      "slug": "25tolife",
      "name": "25 to Life",
      "platform": "PS2",
      "features": {
        "news": {
          "kind": "motd",
          "locales": ["english", "french", "german", "spanish", "italian"],
          "max_items": 1,
          "dated": false,
          "headline": null,
          "body": { "max": 1024, "charset": "utf-8", "multiline": true },
          "shown": 1,
          "help": "Shown on the online menu. Players see the text for their console's language, or the default."
        }
      }
    }
  ]
}
```

| Field | Meaning |
| --- | --- |
| `schema` | Always `revival-admin/v1`. |
| `service` | As in the stats contract: `quetzal`, `reopenedspy`, … |
| `games[]` | Every enabled game that has at least one feature. `slug`, `name` and `platform` match the stats contract's. |
| `features` | One object per feature the game supports. A game lists only what its module implements. |

### `news` descriptor

| Field | Meaning |
| --- | --- |
| `kind` | `motd`: one current message (per locale). `posts`: a list of dated messages. |
| `locales` | Languages the game can show different text for, as lowercase English names (`english`, `french`, `german`, `spanish`, `italian`, `japanese`, `russian`). `[]` when the game shows one text to everyone. |
| `max_items` | For `posts`, how many the service keeps (`0`: no limit). `1` for `motd`. |
| `dated` | Whether items carry a `published` date the game shows. |
| `headline` | `null`, or `{ "source": "first_line", "max": 20 }` when the game shows a headline taken from the body's first line, cut at `max` characters. |
| `body.max` | Longest body, in characters. |
| `body.charset` | What the game can display: `utf-8`, `latin1` (8-bit) or `ascii`. Text outside it is refused (`422`), never transliterated silently. |
| `body.multiline` | Whether line breaks are kept. |
| `shown` | How many items the game displays (the newest first); `0` when it shows every item. |
| `help` | One or two sentences for the editor: where players see it. |

## News items

```json
{
  "id": "default",
  "locale": "",
  "published": null,
  "body": "Welcome back to 25 to Life! Double XP this weekend.",
  "updated_at": "2026-12-12T22:10:03Z",
  "updated_by": "admin@example.org"
}
```

| Field | Meaning |
| --- | --- |
| `id` | String. For `motd`, the locale key: `default` or a name from `locales`. For `posts`, the service's id. |
| `locale` | `""` for text shown in every language (the default); otherwise a name from `locales`. |
| `published` | `YYYY-MM-DD` when `dated`, else `null`. |
| `body` | The text, line breaks as `\n`. |
| `updated_at`, `updated_by` | Last change; `updated_by` is `null` for items written before this API (such as a migrated file or the CLI). |

**Locales default to one text.** An item with `locale: ""` serves every
language that has no item of its own. Revival servers do not translate news:
the hub edits only the default unless the admin asks for per-language text,
and a game with no items at all shows the service's built-in welcome.

| Call | Does | Answer |
| --- | --- | --- |
| `GET /games/{slug}/news` | List items. `posts`: newest `published` first, then newest `id`. `motd`: `default` first, then `locales` order. | `200 { "items": [...] }` |
| `POST /games/{slug}/news` | `posts` only: add `{ "published"?, "locale"?, "body" }` (`published` defaults to today, UTC). | `201` the item |
| `PUT /games/{slug}/news/{id}` | `posts`: replace an item's `published`, `locale` and `body`. `motd`: create or replace the text for that locale key. | `200` the item |
| `DELETE /games/{slug}/news/{id}` | Remove an item. For `motd`, deleting a language falls back to `default`; deleting `default` falls back to the built-in welcome. | `204` |

Bodies are normalized before validation: `\r\n` becomes `\n`, and
surrounding whitespace is trimmed. An empty body is `422`.

## Game modules

Each game implements its features in its own module in the service (for
example `ttl25`'s MOTD, the Mortal Kombat engine's news site, Black Hawk
Down's announcements). The module owns the descriptor, validation and how the
game reads the stored items; the service's admin package only routes, checks
the token and actor, and logs. Storage is the service's PostgreSQL database,
never files.

## Hub side

The hub keeps one entry per service: its loopback base URL and the path of
its token file. It reads `/capabilities` and builds each editor from the
descriptor, so a new game or service needs no hub change. The hub audits
every write in its own audit log as well.
