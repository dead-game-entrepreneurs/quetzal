# Accounts

`internal/storage/accounts` keeps one tenant's accounts in `accounts.json`
(versioned JSON, mode 0600, written through `storage/jsonfile`). One `Store`
serves both Rendez-Vous roles; nothing else may write the file.

- **Identity**: names follow a `NamePolicy`: 3 to 15 printable ASCII
  characters, compared case-insensitively. WCC also allows inner spaces.
  PIDs start at 1000. PID 0, the guest's PID 100 and the server principal's
  PID (2, reserved by the core) are never issued. No account may be named
  `guest`.
- **Credentials**: the store holds the signup "initial hash" (65000 MD5
  rounds), never a password. `ChangePassword` replaces it. The core revokes
  tickets.
- **Profile**: contact (at most 255 bytes) and optional public and private
  `AnyDataHolder` records, kept byte-for-byte (`MaxData` 16 KiB each).
  `ValidateEidos` is the Eidos account schema that 25 to Life and Snowblind
  share. RSV has its own Spark schema in `games/rsvpsp`.

Each tenant keeps its own store under its state directory. 25 to Life uses
the state root; the others use `tenants/<key>/`.
