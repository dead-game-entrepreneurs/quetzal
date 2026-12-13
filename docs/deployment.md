# Deployment and private data

Follow the [README](../README.md) for DNS, ports and initial Compose setup.
The service uses Linux host networking, runs as an unprivileged UID, drops all
container capabilities and has a read-only root filesystem. Only `data/` is
mounted writable. Its owner must match `QUETZAL_UID` and `QUETZAL_GID`.

## State and upgrades

PostgreSQL holds all persistent state: the shared accounts (every title's
players), each title's state documents (25 to Life's community and ranking,
Snowblind's clans, friends, stats and ranking, Rainbow Six Vegas friends and
stats, TDU title data) and each title's private keys (`principal`, TDU's
`p2p`). By default Compose runs `postgres:18` beside Quetzal (the `postgres`
profile, enabled by `COMPOSE_PROFILES=postgres` in `.env`), listening only on
`127.0.0.1:${QUETZAL_PG_PORT}` (default 55441; Tubisoft uses 55440 on the same
host); [Using an external PostgreSQL](#using-an-external-postgresql) replaces
it with a shared server. Set `POSTGRES_PASSWORD` (the superuser, used only to bootstrap) and
`QUETZAL_DB_PASSWORD` in `.env`. The first start creates the `quetzal` role
and a `quetzal` database it owns (`deploy/postgres/`); Quetzal connects as
that role through `QUETZAL_DATABASE_URL` with the password in `PGPASSWORD`,
so its login has no authority outside its own database. The database
counts as healthy only once that login works. If a first start was
interrupted and the login fails, repair it without touching the volume:
`docker compose exec postgres /docker-entrypoint-initdb.d/10-quetzal-role.sh`
creates whatever is missing and resets the role's password from `.env`.
Schema migrations apply on startup. Quetzal refuses to start without a database unless
`QUETZAL_STORAGE=files` keeps state in `QUETZAL_STATE_DIR` (development only;
it wins over a set `QUETZAL_DATABASE_URL`).

Each title and the account store hold a PostgreSQL advisory lock while
Quetzal runs, so a second instance against the same database refuses to
start. Every write goes through the database session holding those locks. If
that session ends (a database restart, say), Quetzal stops with
`the session holding Quetzal's state locks was lost`, since another instance
may own them now; start it again once the database is back. `data/` still holds optional packet captures and the pre-import state.

An empty database over a state directory that still holds state files is a
lost or recreated database volume, not a new installation, so Quetzal refuses
to start (`the PostgreSQL database is empty but ... holds earlier state`)
rather than begin again with no accounts, new keys and reused PIDs. Restore
the latest backup, or run `-import-state` if this is the first move to
PostgreSQL. A new installation, with an empty state directory, starts.

Back up with `pg_dump`, as Tubisoft does (for example from a daily cron;
a deployed host uses [`bin/backup`](#automatic-deployment)). Dumps hold
password hashes, private profiles and every title's keys, so keep them
private, inside `data/`:

```sh
umask 077
mkdir -p data/backups
docker compose exec -T postgres pg_dump -U quetzal -d quetzal --format=custom > data/backups/quetzal-$(date -u +%Y%m%dT%H%M%SZ).dump
```

With an external database, the `pgclient` service runs the same `pg_dump` in a
throwaway `postgres:18` container as the quetzal role:

```sh
docker compose run --rm -T pgclient sh -c 'exec pg_dump -Fc "$QUETZAL_DATABASE_URL"' < /dev/null > data/backups/quetzal-$(date -u +%Y%m%dT%H%M%SZ).dump
```

Restore with `pg_restore` while Quetzal is stopped, as the
[manual restore](#automatic-deployment) below does.

### Using an external PostgreSQL

Quetzal can use a database on a PostgreSQL server it shares with other
services (for example revival-infra's, on `127.0.0.1:55430`) instead of its
bundled one. The server's operator creates a `quetzal` login role and a
`quetzal` database it owns; the role needs no other authority (no superuser,
`CREATEDB` or `CREATEROLE`). In `.env`:

```dotenv
COMPOSE_PROFILES=
QUETZAL_DATABASE_URL=postgres://quetzal@127.0.0.1:55430/quetzal?sslmode=disable
QUETZAL_DB_PASSWORD=<the quetzal role's password>
```

The empty `COMPOSE_PROFILES` leaves the bundled server out; Quetzal starts
without it (its dependency on it is optional). Keep the password out of the
URL: Compose passes `QUETZAL_DB_PASSWORD` to Quetzal as `PGPASSWORD`.
`POSTGRES_PASSWORD` and `QUETZAL_PG_PORT` are then unused. Quetzal applies its
migrations to that database on startup as it does to the bundled one; its
migration table lives in its own database, so it cannot collide with another
service's.

Backups, the deploy script's pre-deploy dump and rollback, and the manual
restore below all work the same way in both modes. Against an external server
they run `pg_dump`, `pg_restore` and `psql` in a throwaway `postgres:18`
container on the host network (the `pgclient` service), logged in with
Quetzal's own URL and password: no superuser, and nothing installed on the
host. Since the quetzal role cannot recreate its database, a restore there
drops every object the role owns and loads the dump in one transaction, which
commits only if the whole dump loaded.

To move an existing installation, once a release with the `pgclient` service
is deployed and while no deployment runs (on a deployed host, use `bin/quetzal`
for `docker compose` and `shared/.env` for `.env`):

1. Stop Quetzal (`docker compose stop quetzal`) and back up the bundled
   database as above (`bin/backup` on a deployed host).
2. Set the three lines above in `.env`.
3. Restore that backup into the empty external database:
   `docker compose run --rm -T pgclient bash -c 'set -o pipefail; { echo "BEGIN; DROP OWNED BY CURRENT_USER;"; pg_restore --no-owner -f - && echo "COMMIT;"; } | psql -X -q -o /dev/null -v ON_ERROR_STOP=1 "$QUETZAL_DATABASE_URL"' < <dump>`.
4. Start Quetzal (`docker compose up -d --wait quetzal`) and check that its
   players and titles are there. The empty-database guard above refuses an
   empty database only while `data/state/` still holds pre-import files.
5. Stop the bundled server: `docker stop quetzal-postgres-1`. Keep its volume
   until the external database has its own backups; `docker volume rm
   quetzal_quetzal-postgres` frees it after that.

Switch modes by hand like this, never through a deployment: the deploy script
dumps and restores whichever database `shared/.env` names, so a deployment
that also switched would back up the wrong one. Moving back is the same
procedure in the other direction, restoring into the bundled database as the
manual restore below does.

### Moving an existing state directory into PostgreSQL

The first PostgreSQL release starts from an empty database. Import the
existing `data/state/` once, while the old release is stopped:

1. Stop Quetzal and back up the whole `data/state/` directory.
2. Build the new image and start only the database:
   `docker compose build quetzal && docker compose up -d postgres`.
   (An older image has no `-import-state`.)
3. Run the import: `docker compose run --rm quetzal -import-state`.
   It merges any title's own `accounts.json` into the shared accounts first
   (see [Merging title accounts](services/accounts.md#merging-title-accounts)),
   then copies the accounts, every title's documents and keys into the
   database in one transaction. It refuses a database that already holds
   state, before the merge changes anything, and says how many accounts,
   documents and keys it holds. The log line `state imported into
   PostgreSQL` gives the counts. If the command was interrupted before that
   line, compare the counts in the refusal with the state directory to see
   whether the import committed.
   Each merged title's `tenants/<key>/account-merge.json` lists every moved
   player; those marked `"other_password": true` must now sign in to that
   title with the password they use in 25 to Life (or the earliest title
   they played).
   If it stops with `account merge`, read the error:
   - Before `tenants/<key>/pre-global-accounts/` exists (for example, the
     disk filled while copying it), nothing was changed: the originals are
     still the live files. Fix the cause, such as freeing disk space, and run
     the import again.
   - Once it exists, the title's live files may already be partly re-keyed
     (Snowblind, for example, writes its ranking before its clans), and the
     shared accounts may hold some of its players. Every retry reads only
     the backup and reaches the same accounts and PIDs. Fix the reported data
     in that backup copy, not in the live file, and run the import again.
4. Start Quetzal: `docker compose up -d`.

Principal keys move with the state, but issued tickets live only in the
running process, so players sign in again after the restart, as after any
restart. Keep `data/state/` as the rollback point: an older release
reads only the state directory and does not see anything written to
PostgreSQL after the import.

Transient rooms are not persisted. Players must sign in again and create fresh
rooms after a restart. The stock game can cache an expired room ID, so leave
online mode completely or reboot without loading a save state.

## Automatic deployment

[`.github/workflows/deploy.yml`](../.github/workflows/deploy.yml) runs when the
"Test and audit" workflow ([`ci.yml`](../.github/workflows/ci.yml)) succeeds on a push to `main`. In the
`production` environment (restricted to `main`) it streams `git archive` of that
revision over SSH with a key that may run only
[`deploy/quetzal-deploy`](../deploy/quetzal-deploy), the same procedure as
Tubisoft's:

1. accept only `deploy <40-hex revision>`, under `shared/deployment.lock`;
2. refuse archive paths that are absolute or contain `..`, and unpack the
   revision into `releases/<revision>`;
3. validate the Compose configuration, build `quetzal:<revision>` and tag the
   running image `quetzal:rollback`;
4. start the bundled PostgreSQL if it is stopped (or wait for an external one
   to answer, refusing to deploy if it does not), write `shared/recovery-required` naming
   the dump below, stop Quetzal (so the dump holds every write), record the
   schema version and take this deployment's own `pg_dump`
   into `backups/pre-deploy-<timestamp>-<revision>/quetzal.dump`, printing its
   path (migrations cannot be undone by an older image). It uses the deployed
   release's Compose file, before any change the candidate makes. If the dump
   fails, the previous release starts again and nothing deploys;
5. make the new image `quetzal:local` and `docker compose up -d --no-build
   --wait` with the release's `compose.yaml` and the host's
   `shared/compose.local.yaml`;
6. if Quetzal does not become healthy within 120 s, stop it. If the schema
   version changed (or cannot be read), the previous image would refuse the
   migrated database, so the script first restores the dump from step 4, as
   the manual restore below does; the only writes it discards are the failed
   release's own. It does not restore an empty dump under a release that was
   already deployed (the database had been lost; see the empty-database guard
   above). Then it retags `:rollback` and brings the previous release back up;
   a failed first deployment only restores the database. On success, point
   `current` at the release.

`shared/recovery-required` is removed once the new release, or the restored
previous one, is healthy. A deployment that was interrupted, or whose restore
or rollback failed, leaves it in place, and the deploy script refuses every
revision until an operator removes it. If the dump it names does not exist, the
deployment stopped before the dump finished and the database is unchanged:
start the release with `bin/quetzal up -d --no-build --wait quetzal` (if there
is a `current`) and remove the file. Otherwise restore that dump as below, or, if the file says the
database was empty before the deployment, the latest `bin/backup` archive.

A deploy that changes the image restarts Quetzal, which disconnects everyone
signed in. Merge when a restart is acceptable.

The host layout is `~/quetzal-service/{releases/<revision>, current, shared/.env,
shared/compose.local.yaml, shared/data/, bin/quetzal, bin/backup, backups/}`.
`shared/data/` is the directory Compose otherwise mounts from `./data` (state
before the PostgreSQL import, captures, resources); `shared/compose.local.yaml`
mounts it instead. `bin/quetzal` runs `docker compose --project-name quetzal
--env-file shared/.env -f current/compose.yaml -f shared/compose.local.yaml`, and
`bin/backup` ([`deploy/quetzal-backup`](../deploy/quetzal-backup)) keeps fourteen
daily `pg_dump` archives in `backups/<timestamp>/quetzal.dump` (cron), from
whichever database `shared/.env` selects.

`shared/.env` sets `COMPOSE_PROFILES=postgres` for the bundled database. A
`shared/.env` written before the database moved behind that profile has no
`COMPOSE_PROFILES` line; the deploy script and `bin/backup` then keep using the
bundled database (the deploy script says so), but plain `bin/quetzal` commands
would not see it, so add the line.

The deploy script restores automatically. If its restore or the rollback
fails, restore by hand from the pre-deploy dump that `shared/recovery-required`
names (the daily archives may postdate the migration):

```sh
dump=backups/pre-deploy-<timestamp>-<revision>/quetzal.dump  # from shared/recovery-required
rev=<the revision being deployed, from shared/recovery-required>
cd ~/quetzal-service && bash -euo pipefail -s "$dump" "$rev" <<'RESTORE'
dump=$1 rev=$2
exec 9>shared/deployment.lock && flock 9   # no deployment can start meanwhile
# The release the dump belongs to; a failed first deployment has only its own.
rel=current
[[ -e current ]] || rel=releases/$rev
grep -q '^COMPOSE_PROFILES=' shared/.env || export COMPOSE_PROFILES=postgres
q() { docker compose --project-name quetzal --env-file shared/.env -f "$rel/compose.yaml" -f shared/compose.local.yaml "$@"; }
q stop quetzal
if grep -qx postgres <<< "$(q config --services)"; then
  # Bundled: recreate the database as the superuser, then restore as quetzal.
  q up -d --no-build postgres              # its healthcheck needs the database being restored
  until q exec -T postgres pg_isready -q -U postgres < /dev/null; do sleep 2; done
  test "$(docker inspect -f '{{range .Mounts}}{{if .Name}}{{.Name}} {{end}}{{end}}' quetzal-postgres-1)" = "quetzal_quetzal-postgres "
  q exec -T postgres pg_restore --list < "$dump" > /dev/null
  q exec -T postgres dropdb -U postgres --force --if-exists quetzal < /dev/null
  q exec -T postgres psql -v ON_ERROR_STOP=1 -U postgres -c 'CREATE DATABASE quetzal OWNER quetzal' \
    -c 'REVOKE ALL ON DATABASE quetzal FROM PUBLIC' < /dev/null
  q exec -T postgres pg_restore -U quetzal -d quetzal --no-owner \
    --exit-on-error --single-transaction < "$dump"
else
  # External: as quetzal, drop what it owns and load the dump in one transaction.
  q run --rm --no-deps -T pgclient pg_restore --list < "$dump" > /dev/null
  q run --rm --no-deps -T pgclient bash -c 'set -o pipefail
    { echo "BEGIN; DROP OWNED BY CURRENT_USER;"; pg_restore --no-owner -f - && echo "COMMIT;"; } |
      psql -X -q -o /dev/null -v ON_ERROR_STOP=1 "$QUETZAL_DATABASE_URL"' < "$dump"
fi
if [[ -e current ]]; then
  docker tag quetzal:rollback quetzal:local
  q up -d --no-build --wait --wait-timeout 120 quetzal
fi
rm -f shared/recovery-required             # allow deployments again (only once healthy)
RESTORE
```

The deploy script tags `quetzal:rollback` from the Quetzal container that was
running when the deployment started, so it is the image of the release in
`current`. If Quetzal was not running then, the tag may be older: check it with
`docker image inspect` before restoring.

To set it up on a new host, as the deploy user (in the `docker` group):

1. `mkdir -m 700 -p ~/quetzal-service/{releases,shared/data,bin,backups}`.
2. Write `shared/.env` (mode 0600, from `.env.example`, as under
   [State and upgrades](#state-and-upgrades) and, for a shared server,
   [Using an external PostgreSQL](#using-an-external-postgresql))
   and `shared/compose.local.yaml`:
   ```yaml
   services:
     quetzal:
       volumes:
         - /home/<user>/quetzal-service/shared/data:/data:Z
   ```
3. Install `bin/quetzal` as described above and `bin/backup` from
   `deploy/quetzal-backup` (mode 0700), and a daily cron for `bin/backup`.
4. Install `deploy/quetzal-deploy` as root-owned `/usr/local/sbin/quetzal-deploy`.
5. Deploy the first revision once by hand:
   `git archive <rev> | ssh <host> SSH_ORIGINAL_COMMAND="deploy <rev>" /usr/local/sbin/quetzal-deploy`,
   or through the key once it is installed, so that `current` exists (import
   the state first, as above, if moving an existing installation).
6. Add a dedicated ed25519 key to the deploy user's `authorized_keys` as
   `restrict,command="/usr/local/sbin/quetzal-deploy" <key>`, and set the
   `production` environment secrets `QUETZAL_DEPLOY_KEY` (the private key),
   `QUETZAL_KNOWN_HOSTS` (the host's verified `known_hosts` lines),
   `QUETZAL_RACK_HOST` and `QUETZAL_RACK_USER`.

## Admin API

Revival Hub edits 25 to Life's message of the day through the
[admin API](services/admin.md) on the loopback stats listener. It is off
until `QUETZAL_ADMIN_TOKEN_FILE` names a token file inside the container.
Generate the token on the host, without printing it, and keep it beside
`shared/.env` (`~/quetzal-service` on a deployed host; any private path
otherwise):

```sh
cd ~/quetzal-service
(umask 077 && openssl rand -hex 32 > shared/admin-token)
```

The file must be readable by `QUETZAL_UID`; the hub reads the same file (its
entry for Quetzal names this path and `http://127.0.0.1:18130`), so if the hub
runs as another user, give that user read access through a shared group and
mode 0640 rather than making the file world-readable. Mount it read-only in
`shared/compose.local.yaml` (Compose merges this with the `data` mount by
target path):

```yaml
services:
  quetzal:
    volumes:
      - /home/<user>/quetzal-service/shared/data:/data:Z
      - /home/<user>/quetzal-service/shared/admin-token:/run/secrets/quetzal-admin-token:ro,z
```

and add `QUETZAL_ADMIN_TOKEN_FILE=/run/secrets/quetzal-admin-token` to
`shared/.env`. The lowercase `z` shares the SELinux label with the hub; hosts
without SELinux ignore it. Then recreate the container
(`bin/quetzal up -d --no-build --wait quetzal`; a deploy does the same). A
missing or short token file stops Quetzal with `configuration invalid`.
Without the variable the API answers 404, as before. To change the token,
write a new file the same way, restart Quetzal and update the hub.

Check it from the host without echoing the token:

```sh
curl -fsS -H "Authorization: Bearer $(cat shared/admin-token)" http://127.0.0.1:18130/api/admin/v1/capabilities
```

The message of the day used to come from a JSON file
(`QUETZAL_TTL_MOTD_FILE`). That setting is gone and no longer read: remove it
from `shared/.env` with the file it named, and re-enter the text through the
hub (or a `PUT` to `/api/admin/v1/games/25tolife/news/default`) after the
first deployment with the admin API. Until then players see the built-in
welcome.

## Selecting games and reserving ports

`QUETZAL_GAMES` defaults to `25tolife`. Set it to `tdu` or `25tolife,tdu` to
enable the experimental TDU adapter. Unknown or duplicate keys are rejected.
Only enabled adapters read their game settings. Shared HTTP and all enabled
UDP services start together; configuration, bind or runtime failure stops the
whole instance rather than leaving a partially running selection.

For both games with 25 to Life relay/adaptive mode, set an explicit nonoverlapping
relay pool in `.env`:

```dotenv
QUETZAL_GAMES=25tolife,tdu
QUETZAL_RELAY_MODE=adaptive
QUETZAL_RELAY_FIRST_PORT=30400
QUETZAL_RELAY_LAST_PORT=30527
```

The old 30200–30327 pool includes TDU's UDP 30200/30201 authentication/secure
listeners. Quetzal validates static and lazy-reserved UDP ranges before binding
and rejects overlaps; it does not automatically change ranges. Forward the new
relay pool and TDU's physical UDP 30200, 30201, 8124 and 8122 alongside the
existing 25 to Life ports. TDU's logical 9000–9004 native-service destinations
are tunnel fields, not firewall ports. Direct-only 25 to Life reserves no relay
pool.

Keep the existing 25 to Life DNS and TCP-80 patch route. TDU additionally needs
`tdulive.quazal.net` directed to its advertised IPv4, with DNAS routing separate.
See the [TDU run guide](games/tdu/running.md) for `QUETZAL_TDU_*` overrides,
generated policies and recovered startup handoff. Session/discovery, peer
introductions and title services are implemented; stock online entry, cruising
and race completion still require community validation.

### Preparing a combined hosted test

Build/test the intended commit before restarting the live service. Keep the old
image, private `.env` and a stopped-state backup together for rollback. Do not
replace 25 to Life accounts or keys with local test state. Set the combined-game
and relay values above, retaining `QUETZAL_LOG_LEVEL=debug` and the existing
capture path for this testing window. New title-data storage preserves legacy SDK
text bytes across restarts; older v1 TDU files migrate on a successful write.

On a host managed by UFW, allow the additional ports before switching the running
image. For the default TDU ports and the combined relay example:

```sh
sudo ufw allow 8122/udp comment 'Quetzal TDU native proxy'
sudo ufw allow 8124/udp comment 'Quetzal TDU native master'
sudo ufw allow 30200:30201/udp comment 'Quetzal TDU auth and secure'
sudo ufw allow 30400:30527/udp comment 'Quetzal 25 to Life native relay'
sudo ufw status
```

Existing 25 to Life listeners remain required. If the old relay rule already
allows 30200–30327, it covers TDU's 30200/30201; retain it until after the switch.
Do not remove a firewall rule before confirming no other service needs it. A
provider firewall or router must allow the same UDP destinations. TCP8082 can
remain restricted to local diagnostics; the retail patch request uses TCP80.

Add exactly `tdulive.quazal.net` → the host's advertised IPv4 to the existing DNS
service, retaining every 25 to Life and DNAS record. The included
[TDU DNS example](../configs/tdu.dns.yaml) is for revive-dns. An existing
`tsfp_online --dns` deployment instead accepts the same record through its
`--dns-static-a tdulive.quazal.net=SERVER_IPV4` option; update its persistent
Compose configuration rather than editing a generated container command.
Verify both names through the actual public resolver:

```sh
dig +short @SERVER_IPV4 ttlliveps2.quazal.net A
dig +short @SERVER_IPV4 tdulive.quazal.net A
```

Both must return the advertised server IPv4. A system resolver answer is not a
check of the game resolver. DNS/container recreation is a separate maintenance
step; preserve the existing DNAS addresses and other games' mappings.

After starting the intended build, check `/healthz` for both tenant keys,
`/games/tdu/connectivity` and the preserved `/connectivity` and `/TTL/` routes.
Confirm the four TDU listeners and existing 25 to Life listeners with `ss -lunp`.
The relay pool binds on demand, so an unused pool need not appear in `ss`.
Confirm effective debug/capture settings in the running container, then correlate
the first fresh-boot tester connection with logs. Run host/UDP probes without
claiming that they establish a playable retail session.

When ordinary mission activity counters are desired, install the private
0600 activity catalog under the data mount and configure
`QUETZAL_TDU_ACTIVITY_CATALOG=/data/resources/activity-catalog.json`. This is
optional protocol metadata, not an ISO/asset dependency; see
[the catalog notes](games/tdu/presence.md). FreeRide and Drive-In discovery do not
require the catalog. Keep captures/backups outside Git.

### Adding Snowblind to an existing host

Enable `snowblind` alongside the existing game selection. Preserve every live
tenant's keys, accounts and state; do not copy local emulator-test state to the
host. Snowblind keeps its own principal key, Ranking metadata, friends, clans
and receipt-based statistics as tenant state in PostgreSQL; its players use the
shared accounts.
Keep the matching pre-upgrade image, private environment/configuration and a
stopped-state backup before replacing the service.

Its defaults are UDP 13015/13016 and adaptive relay UDP 30800–30927. Check
other hosted services as well as Quetzal tenants before choosing a pool. For
example, a host with Commandos already using 30800–30927 can retain that setting
and assign Snowblind a separate pool:

```dotenv
QUETZAL_GAMES=25tolife,tdu,wcc,commandos,snowblind
QUETZAL_SNOWBLIND_PAYLOAD_MODE=plain
QUETZAL_SNOWBLIND_RELAY_MODE=adaptive
QUETZAL_SNOWBLIND_RELAY_FIRST_PORT=31000
QUETZAL_SNOWBLIND_RELAY_LAST_PORT=31127
```

Allow UDP 13015–13016 and the chosen relay pool through the host/provider
firewall. Relay sockets bind on demand. Add all four names from
[the Snowblind DNS example](../configs/snowblind.dns.yaml) to the persistent
resolver configuration; retain the other games and separate DNAS answers.
Route TCP80 requests for the three patch hosts to the Quetzal manifest:

```nginx
server {
    listen 80;
    server_name sb1.patch.eidos.com sb2.patch.eidos.com sb3.patch.eidos.com;
    location /psb1a/ {
        proxy_pass http://127.0.0.1:8082;
    }
    location / { return 404; }
}
```

Test nginx configuration before reloading. Check `/psb1a/scea.txt` returns
HTTP200 with the two-line no-update manifest in the
[run guide](games/snowblind/running.md#dns-and-http), and that the existing
25 to Life `/TTL/final-version.txt` still returns an empty HTTP404.
Verify all four A records through the actual game resolver, then `/healthz`
for all five tenants and `/games/snowblind/connectivity` for `adaptive` mode.
Check the selected relay range in the running container's `QUETZAL_SNOWBLIND_RELAY_*` settings. UDP handshake probes establish endpoint reachability;
retail Internet join/gameplay still needs a client test. Keep existing capture
preferences; raw capture remains disabled by default for new installations.

The 2026-11-24 RackNerd deployment retained the existing 25 to Life
30400–30527 and Commandos 30800–30927 adaptive pools, adding Snowblind on
31000–31127. Public resolver checks passed for all fourteen Quetzal names and
the three preserved regional DNAS answers. Both games' patch HTTP responses,
all five adapters' auth/secure SYN replies, and UDP reachability at both ends
of the Snowblind relay pool passed. Production state was backed up while stopped;
existing state-file checksums matched after startup. These deployment probes
complement the LAN retail tests; Internet gameplay still needs client validation.

### Moving a standalone TDU research installation

Stop the old standalone process and Quetzal before moving state. Preserve its
TDU principal key, account store and peer key together under
`QUETZAL_STATE_DIR/tenants/tdu/` (`./data/state/tenants/tdu/` with Compose).
Do not mix those records with the 25 to Life files at the state root. Keep a
stopped-state backup before replacing any already-created TDU tenant files.
Then import the state directory into PostgreSQL as in
[moving an existing state directory](#moving-an-existing-state-directory-into-postgresql);
its accounts merge into the shared accounts.

The Ghidra projects, extracted disc files, captures and research scripts stay in
the sibling `tdu-server` workspace. Quetzal has no runtime dependency on it.
No disc images or original XML assets are required to run the generated default
network/no-awards policy.

## Rename from the development project

The earlier development name was Eyetwo. Quetzal uses `cmd/quetzal`, the
`QUETZAL_` environment prefix, and the `quetzal` Compose project/service.
Old `EYETWO_` variables are not read. Stop the old Compose service before
starting Quetzal to avoid listener conflicts. Move the contents of the old
`work/state/` directory into `data/state/` without changing keys or account files.
Keep the old `.env` private and translate its variable names.

Captures, generated probes, cached builds, extracted disc assets and Ghidra
projects are development artifacts. Archive them outside the repository if
needed; they are not required to run the server.

## Accounts and diagnostics

Retail authentication requires password-derived hashes that act as account
secrets. The Eidos profile format may also contain contact and personal fields
entered by players. Quetzal persists those records to serve the unmodified
client; keep state and backups private and use game-specific passwords.

Raw packet recording is **off by default**. For a temporary investigation, set
`QUETZAL_CAPTURE_DIR=/data/captures` in `.env` and recreate the container. The
recorder stores full inbound/outbound backend payloads in mode-0600 files,
rotating at 16 MiB with three backups. These files can contain account proofs,
profile fields and addresses. Clear the variable and recreate the container
when finished. 25 to Life native relay payloads are forwarded without being
recorded by this backend recorder. TDU's native master/proxy endpoints do use the recorder,
including handshake and encrypted traffic in both directions.

With multiple tenants, recordings live in `/data/captures/25tolife/` and
`/data/captures/tdu/`, each with its own rotation limit. With one tenant, files
stay directly under the configured capture directory for compatibility. A
requested capture write failure stops the instance. `/healthz` lists enabled
tenants; HTTP handlers have scoped `/games/{key}/` mounts, while 25 to Life keeps
its original `/TTL/` and `/connectivity` routes.

`QUETZAL_LOG_LEVEL=debug` enables packet metadata ([logging](logging.md) lists
the events and fields). Normal JSON logs are rotated separately by Docker, at
three 10 MB files; debug logging fills that quickly, so raise `max-size` and
`max-file` in a local Compose override while troubleshooting. Avoid publishing raw logs or captures in issues; share a
redacted protocol/method and the observed game behavior instead.

Connection-close reasons and 25 to Life room/search summaries also identify
which filters excluded a room and which room IDs were returned. See
[logging](logging.md#diagnostic-events) for event names and correlation fields.

## 25 to Life connection modes

`direct` publishes real peer addresses. `relay` publishes proved virtual
endpoints for native traffic. `adaptive` offers direct first and a native
fallback candidate. Stock direct play and forced-relay gameplay are confirmed;
blocked-direct adaptive fallback remains a field test. All players must reconnect
and create fresh rooms after a mode change. Existing direct sessions do not
migrate to the relay during a mid-game failure.

Forward the configured relay UDP pool as well as backend ports when hosting
behind NAT. DNS and a TCP-80 patch-check web server are separate services.
