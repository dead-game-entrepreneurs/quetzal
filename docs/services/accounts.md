# Accounts

`internal/storage/accounts` keeps every player's account in one `Store`
that `cmd/quetzal` opens once, under the account lock, and hands to every
title. The store keeps all accounts in memory and commits each change to its
`Backend` before publishing it: PostgreSQL tables in production
(`internal/storage/postgres`), or the state root's `accounts.json` (versioned
JSON, format 3) with `QUETZAL_STORAGE=files` (which wins over a set
`QUETZAL_DATABASE_URL`) and in tests. Titles open their
own file only when run standalone.

- **Identity**: one name, password and PID per player across every title.
  Names are 3 to 15 printable ASCII characters, compared case-insensitively.
  The shared store accepts inner spaces (`accounts.Global`), and each title
  checks its own rule at login and signup (`rendezvous.Options.Names`): WCC
  allows inner spaces, the others don't. PIDs start at 1000. PID 0, the
  guest's PID 100 and the server principal's PID (2, reserved by the core)
  are never issued. No account may be named `guest`.
- **Credentials**: the store holds the signup "initial hash" (65000 MD5
  rounds), never a password. `ChangePassword` only persists a new one: the
  caller revokes tickets, as AccountManagement 25/4 does.
- **Profile**: one contact (at most 255 bytes) and, per title, public and
  private `AnyDataHolder` records kept byte-for-byte (`Account.Records(title)`,
  `MaxData` 16 KiB each). `ValidateEidos` is the Eidos schema that 25 to Life
  and Snowblind use; Rainbow Six Vegas has its own Spark schema.

## Merging title accounts

The merge works on state directories: at a file-based start, or as the first
step of `quetzal -import-state` before the state moves into PostgreSQL.

Before accounts were shared, every title but 25 to Life had its own
`tenants/<key>/accounts.json`, each numbering PIDs from 1000. At startup,
`cmd/quetzal` merges any such file that still exists, for every known title
whether enabled or not: WCC, Commandos, Snowblind and Rainbow Six Vegas, then
TDU last (it barely works outside tests, so its passwords are the least used):

1. It copies the title's state files once into
   `tenants/<key>/pre-global-accounts/` and from then on reads only that copy.
2. Each account, in PID order, joins the shared store (`Store.Merge`):
   - same name (case-insensitive): the same player, whatever the password.
     The community is small and players reuse their name in every title, not
     always their password. The shared account keeps the name, PID and
     password it already has (25 to Life's, then the earliest title's) and
     gains the title's profile records. A player who used another password
     here must use the shared one from now on: the title's report marks them
     `"other_password": true` and the log warns
     `account merged under another title's password`;
   - two accounts of the same title are never merged into one shared
     account; the second is renamed to fit `<name>_<suffix>` within 15
     characters (suffixes `tdu`, `wcc`, `csf`, `psb`, `rsv`);
   - new name: a new account with a new PID.
3. The title re-keys its saved data from the backup into its live files:
   TDU title data (game and event stats with their player names, event keys,
   challenge owners and creator names);
   Snowblind's ranking record, clans (founders, members, officers, unread
   notices, invitations, declines, notice authors), friends, blocks and stat
   receipts; Rainbow Six Vegas friendships, requests and career statistics.
   WCC and Commandos keep nothing else per player. Data naming a PID the title
   never issued stops the merge rather than guess.
4. It writes every moved account to `tenants/<key>/account-merge.json`
   (replacing one an interrupted run left), then removes the title's
   `accounts.json`, which marks the title done.

Every step is repeatable: a merge that stops part way reads the same backup
and reaches the same accounts and PIDs on the next start.
