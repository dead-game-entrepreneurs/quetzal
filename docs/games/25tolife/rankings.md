# Player rating, lobby ranks and MOTD

## Sources and attribution

[michal-kapala/25tl-rdv](https://github.com/michal-kapala/25tl-rdv/tree/6d10c7469ea12c1028a44e14fceb1fb27c88c5c3)
provided the research lead to the original publisher's
[statistics FAQ, archived December 23, 2007](https://web.archive.org/web/20071223122600/http://stats.25tolife.com/faq/).
Its personal-stat schema also helped identify the server-owned rank slot in
the 102-value reply, consistent with the stock executable's consumers.
Credit to michal-kapala and the contributors to that earlier restoration.

The reference repository's [LICENSE](https://github.com/michal-kapala/25tl-rdv/blob/6d10c7469ea12c1028a44e14fceb1fb27c88c5c3/LICENSE)
contains MIT terms **and Commons Clause v1.0**, including a restriction on
selling the software and related services. It is not plain MIT. Quetzal's Go
implementation models the original FAQ and recovered executable behavior;
the public schema/documentation was also consulted. This source acknowledgment
is not a complete implementation-similarity audit. See the repository-wide
[provenance and licensing review](../../../THIRD_PARTY_NOTICES.md) for its scope and
limits; acknowledgment does not replace the applicable upstream terms.

## Rating calculation

Players start at 1600. Rating is separate from accumulated raw round counters.
Overall rating occupies wire index 0; leaderboard rank occupies index 15.
The latter is read into the local online interface by `0x00347be8` and copied
to the replicated lobby rank during player setup. Side-specific rating fields
use the same global rating. Existing counters and report receipts remain
unchanged; old records without a rating field receive the default 1600.
There is no speculative historical rating backfill from accumulated totals.

The round's MVP performance score is calculated from the 87-value personal
report:

```text
score = 2 * (kills - team kills) - deaths - suicides
        - law-enforcement NPC kills + apprehensions
        + 2 * tags + 5 * (raid captures + robbery escapes)
```

An apprehension already counts as a kill, so its additional award is one point,
for three total. Adding another three would count that reward twice.

For each opponent on the other team:

```text
expected = 1 / (1 + 10^((opponentRating - playerRating) / 400))
actual   = 1 for a higher MVP score, 0.5 for a tie, 0 for lower
delta    = (16 + eligiblePlayerCount) * sum(actual - expected)
```

**Source ambiguity:** the FAQ's introductory equation prints a product of
differences, while its worked example explicitly adds them. Quetzal follows
the worked example's sum. Its four players finish at 1600, 2005, 1415 and 1780,
using nearest-integer rounding. This choice is covered by regression tests.
Player rating is bounded below by zero and above by the signed 32-bit range
used for lobby values. Calculations use one frozen set of prior ratings for
the whole round; player update order cannot change an opponent's baseline.

Only a TTLRound associated with Ranking 1 by `26/2`, whose host staging room
had Ranked Match enabled, qualifies. The authenticated host supplies the
expected roster. Each player's authenticated, nonempty personal report supplies
their own performance; participant aggregate copies cannot rate other players.
The server settles once all expected personal reports arrive or are explicitly
empty. A two-minute deadline settles the valid reporters if others never
report. Missing, empty or invalid performance rows are excluded, not invented.
A round without the authoritative roster cannot change ratings.

Pending rows and completion markers persist atomically with the statistics.
Duplicate reports, reloads and expiry cannot rate a completed round twice.
Unranked/staging reports still follow existing statistics handling but do not
affect skill rating. Clan skill starts at 1600, gains one point for a member's
rating increase, loses one for a decrease, and cannot fall below zero. Clan
membership is captured when rating collection begins; later joins do not
receive earlier members' changes.

## Lobby icons

The FAQ documents these native display rules:

| Standing / rating | Lobby icon |
| --- | --- |
| Leaderboard ranks 1–10 | Corresponding number; takes priority over stars |
| Below 1600, outside top ten | No rating star |
| 1600–1699 | One star |
| 1700–1799 | Two stars |
| 1800–1999 | Three stars |
| 2000–2199 | Four stars |
| 2200 and above | Five stars |

Equal ratings share the competition rank (one plus the number of higher-rated
players); PID gives tied rows stable display order. Top, ladder and explicit
player queries use the same rating and rank fields. Debug logging records
returned rank/rating and expected number/star selection. Rendering still needs
verification in the unmodified PS2 game; no client patch or custom icon is used.
The FAQ also identifies leaderboard gun/badge symbols as the side with more
Criminal/Law Enforcement wins. These are distinct from skill stars and numbers.

## Message of the day

`101/38` accepts an SDK locale string and returns an SDK message string.
The messages live in PostgreSQL (`news_items`, game `25tolife`) and are
edited through the [admin API](../../admin-api.md) as the `news` feature, kind
`motd` ([`motd.go`](../../../internal/games/ttl25/motd.go); see
[admin API](../../services/admin.md)). There is one message per locale key:
`default` (shown to every language without its own message) and `english`,
`french`, `german`, `spanish` and `italian`.

Each `101/38` request reads the stored messages, so an edit applies to the
next request without a restart or disconnecting anyone. The client's locale is
case-insensitive, and standard tags such as `en-US` and `fr-FR` match
`english` and `french`. The player sees their locale's message, else
`default`, else the built-in `Welcome to Quetzal. Have fun!`. Deleting a
language's message falls back to `default`; deleting `default` falls back to
the built-in welcome. If the database cannot be read, the request logs
`motd read failed` at `warn` and sends the built-in welcome.

A message is at most 1024 UTF-8 bytes (and so at most 1024 characters), keeps
line breaks, and may contain no control characters other than line feed,
carriage return and tab; the API trims surrounding whitespace, turns `\r\n`
into `\n` and refuses an empty message. The game takes the SDK string and
converts it to its own bounded text form (below); which characters beyond
ASCII the menu font draws is not yet verified, so the descriptor advertises
`utf-8`. A client that already shows a message needs to re-enter online mode to
request a new one (below). With `QUETZAL_STORAGE=files` (development) the
messages are kept in memory only and are lost on restart.

### Message disappears after leaving a room

Retail testing confirmed the welcome message on initial online entry, followed
by its disappearance when returning from a match/lobby. The observed secure
connection requested `101/38` once at login, left its room through `50/1`, and
did not request the MOTD again. Reconnecting produced a new `101/38` request.
The server recorded no MOTD reload errors in that sequence.

Read-only analysis of the unmodified SLUS-210.16 executable identifies the
display lifecycle:

- Multiplayer-menu entry `0x0018f9a8` explicitly calls `0x0016ca40` with an
  empty string. That setter clears the title and body widgets (`0x11b` and
  `0x11a`). This clears the display, not necessarily the cached message.
- MOTD completion callback `0x0018fcd8` repopulates those widgets from the
  online interface's cached buffer at `+0x3f8` after a successful request.
- Request state `0x0034c8e8` invokes writer `0x003573e0`, then copies its result
  into that buffer through `0x00342c18`. The latter converts the SDK string
  into the title's bounded local text representation.

This is an unresolved stock-client display limitation. No native server
notification that reruns this menu refresh has been verified. Sending an
unsolicited duplicate method-38 response is not a supported refresh mechanism
and is not implemented. Re-entering online mode supplies the normal initial
request again; no client patch or forced disconnect is used to refresh the
message. A server-only workaround would need a verified native refresh event
before deployment.

The [native-updater investigation](native-updater.md) confirms the original
game's memory-card update mechanism and documents why delivering this menu fix
through it is not yet verified. That research does not introduce emulator patches.
