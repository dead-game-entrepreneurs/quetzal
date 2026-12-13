// Package postgres is Quetzal's production store: the shared account
// directory (accounts and per-title account records) and every tenant's
// state documents, private keys and exclusive lock, in one PostgreSQL
// database. It implements accounts.Backend and storage.Tenant.
package postgres

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/ddl"
	"github.com/dead-game-entrepreneurs/quetzal/internal/protocol/kerberos"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage"
	"github.com/dead-game-entrepreneurs/quetzal/internal/storage/accounts"
)

// ErrDatabaseURL reports an unparsable connection string. The driver's own
// parse error is dropped because it can quote the password.
var ErrDatabaseURL = errors.New("postgres: the database URL is not a valid PostgreSQL connection string")

// timeout bounds each storage operation; game handlers wait on them.
const timeout = 10 * time.Second

// DB is one connection pool plus the connection that holds this process's
// tenant locks (PostgreSQL session advisory locks belong to a connection).
type DB struct {
	pool *pgxpool.Pool

	lockMu sync.Mutex
	lock   *pgxpool.Conn
	held   map[string]bool
	// lost is set once the lock session is gone; every later write fails.
	lost   error
	onLost func(error)
	stop   chan struct{}
}

// ErrLockLost reports that the session holding this process's state locks
// ended (a database restart, say). Another instance may own the locks now,
// so this one refuses every write and should stop.
var ErrLockLost = errors.New("postgres: the session holding Quetzal's state locks was lost; another instance may own them now")

// lockCheck is how often an idle lock session is checked.
const lockCheck = 5 * time.Second

// OnLost sets the function called (once, on its own goroutine) when the lock
// session is lost.
func (db *DB) OnLost(fn func(error)) {
	db.lockMu.Lock()
	defer db.lockMu.Unlock()
	db.onLost = fn
}

// querier is a pool or the lock connection.
type querier interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
	Begin(context.Context) (pgx.Tx, error)
}

// write runs fn where writes are fenced by this process's locks: on the
// connection holding them once it holds any, so a write succeeds only while
// that session (and so every lock) is alive. Before any lock is taken
// (imports, tests) it uses the pool.
func (db *DB) write(ctx context.Context, fn func(querier) error) error {
	db.lockMu.Lock()
	defer db.lockMu.Unlock()
	if db.lost != nil {
		return db.lost
	}
	if db.lock == nil || len(db.held) == 0 {
		return fn(db.pool)
	}
	err := fn(db.lock)
	if err != nil {
		db.checkLocked()
		if db.lost != nil {
			return db.lost
		}
	}
	return err
}

// checkLocked marks the locks lost if their session no longer answers. Its
// own deadline starts here, after any wait for the lock mutex or a slow
// write, so a busy database is not mistaken for a lost session.
func (db *DB) checkLocked() {
	if db.lock == nil || db.lost != nil {
		return
	}
	ctx, cancel := op()
	defer cancel()
	if err := db.lock.Ping(ctx); err == nil {
		return
	}
	db.lost = ErrLockLost
	db.held = map[string]bool{}
	if db.onLost != nil {
		go db.onLost(ErrLockLost)
	}
}

// watch checks the lock session while the process holds locks, so a lost
// session stops the instance even when nothing writes.
func (db *DB) watch(stop chan struct{}) {
	ticker := time.NewTicker(lockCheck)
	defer ticker.Stop()
	for {
		select {
		case <-stop:
			return
		case <-ticker.C:
			db.lockMu.Lock()
			db.checkLocked()
			lost := db.lost != nil
			db.lockMu.Unlock()
			if lost {
				return
			}
		}
	}
}

// Open connects, checks the connection and applies pending migrations.
func Open(ctx context.Context, url string) (*DB, error) {
	config, err := pgxpool.ParseConfig(url)
	if err != nil {
		return nil, ErrDatabaseURL
	}
	pool, err := pgxpool.NewWithConfig(ctx, config)
	if err != nil {
		return nil, err
	}
	if err := pool.Ping(ctx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("postgres: connect: %w", err)
	}
	if err := migrate(ctx, pool); err != nil {
		pool.Close()
		return nil, err
	}
	return &DB{pool: pool, held: map[string]bool{}}, nil
}

// Close releases every lock this process holds and closes the pool.
func (db *DB) Close() {
	db.lockMu.Lock()
	if db.stop != nil {
		close(db.stop)
		db.stop = nil
	}
	if db.lock != nil {
		db.lock.Release()
		db.lock = nil
	}
	db.lockMu.Unlock()
	db.pool.Close()
}

func op() (context.Context, context.CancelFunc) {
	return context.WithTimeout(context.Background(), timeout)
}

// Accounts is the backend of the shared account store (accounts.OpenBackend).
func (db *DB) Accounts() accounts.Backend { return accountBackend{db} }

type accountBackend struct{ db *DB }

func (b accountBackend) Load() ([]accounts.Account, uint32, error) {
	ctx, cancel := op()
	defer cancel()
	var next int64
	if err := b.db.pool.QueryRow(ctx, `SELECT next_pid FROM account_sequence WHERE id = 1`).Scan(&next); err != nil {
		return nil, 0, err
	}
	rows, err := b.db.pool.Query(ctx, `SELECT pid, name, initial_hash, contact FROM accounts ORDER BY pid`)
	if err != nil {
		return nil, 0, err
	}
	byPID := map[uint32]int{}
	var list []accounts.Account
	for rows.Next() {
		var pid int64
		var a accounts.Account
		var hash []byte
		if err := rows.Scan(&pid, &a.Name, &hash, &a.Contact); err != nil {
			rows.Close()
			return nil, 0, err
		}
		a.PID = uint32(pid)
		copy(a.InitialKey[:], hash)
		byPID[a.PID] = len(list)
		list = append(list, a)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	records, err := b.db.pool.Query(ctx, `SELECT pid, title, public_type, public_data, private_type, private_data FROM account_records`)
	if err != nil {
		return nil, 0, err
	}
	defer records.Close()
	for records.Next() {
		var pid int64
		var title string
		var r accounts.Records
		if err := records.Scan(&pid, &title, &r.Public.Type, &r.Public.Payload, &r.Private.Type, &r.Private.Payload); err != nil {
			return nil, 0, err
		}
		i, ok := byPID[uint32(pid)]
		if !ok {
			return nil, 0, errors.New("postgres: account records without an account")
		}
		if list[i].Data == nil {
			list[i].Data = map[string]accounts.Records{}
		}
		list[i].Data[title] = r
	}
	return list, uint32(next), records.Err()
}

// Commit writes one created or changed account, its records and the PID
// counter in one transaction.
func (b accountBackend) Commit(_ map[string]accounts.Account, a accounts.Account, next uint32) error {
	ctx, cancel := op()
	defer cancel()
	return b.db.write(ctx, func(q querier) error {
		tx, err := q.Begin(ctx)
		if err != nil {
			return err
		}
		defer tx.Rollback(ctx)
		if a.PID != 0 {
			if err := saveAccount(ctx, tx, a); err != nil {
				return err
			}
		}
		if _, err := tx.Exec(ctx, `UPDATE account_sequence SET next_pid = greatest(next_pid, $1) WHERE id = 1`, int64(next)); err != nil {
			return err
		}
		return tx.Commit(ctx)
	})
}

// ErrPIDTaken refuses to store an account over a different player's PID.
var ErrPIDTaken = errors.New("postgres: the PID already belongs to another account")

// storedText is what a text column can hold of a client string: invalid
// UTF-8 bytes become U+FFFD (accounts.StoredText), as the JSON account file
// stored them, and NUL, which only an old account file can carry, is
// dropped, so the stored text never grows past what was validated.
func storedText(s string) string {
	return strings.ReplaceAll(accounts.StoredText(s), "\x00", "")
}

func saveAccount(ctx context.Context, tx pgx.Tx, a accounts.Account) error {
	contact := storedText(a.Contact)
	if len(contact) > 255 {
		// Refused before commit: the account loader would reject it.
		return fmt.Errorf("postgres: account %d's contact is %d bytes once stored, over 255", a.PID, len(contact))
	}
	// An existing row is updated only if it is the same player (same name):
	// a PID is never handed to someone else.
	tag, err := tx.Exec(ctx, `INSERT INTO accounts (pid, name, name_key, initial_hash, contact) VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (pid) DO UPDATE SET name = excluded.name, name_key = excluded.name_key,
		initial_hash = excluded.initial_hash, contact = excluded.contact, updated_at = now()
		WHERE accounts.name_key = excluded.name_key`,
		int64(a.PID), a.Name, strings.ToLower(a.Name), a.InitialKey[:], contact)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrPIDTaken
	}
	for title, r := range a.Data {
		if _, err := tx.Exec(ctx, `INSERT INTO account_records (pid, title, public_type, public_data, private_type, private_data)
			VALUES ($1, $2, $3, $4, $5, $6) ON CONFLICT (pid, title) DO UPDATE SET public_type = excluded.public_type,
			public_data = excluded.public_data, private_type = excluded.private_type, private_data = excluded.private_data, updated_at = now()`,
			int64(a.PID), title, r.Public.Type, payload(r.Public), r.Private.Type, payload(r.Private)); err != nil {
			return err
		}
	}
	return nil
}

// payload never stores NULL for an empty body.
func payload(d ddl.AnyData) []byte {
	if d.Payload == nil {
		return []byte{}
	}
	return d.Payload
}

// Tenant is one title's documents, keys and lock.
func (db *DB) Tenant(key string) storage.Tenant { return tenant{db, key} }

type tenant struct {
	db  *DB
	key string
}

func (t tenant) Doc(name string) storage.Doc { return document{t, name} }

type document struct {
	t    tenant
	name string
}

func (d document) Read(limit int64) ([]byte, bool, error) {
	ctx, cancel := op()
	defer cancel()
	var data []byte
	err := d.t.db.pool.QueryRow(ctx, `SELECT data FROM tenant_documents WHERE tenant = $1 AND name = $2`, d.t.key, d.name).Scan(&data)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil, false, nil
	}
	if err != nil {
		return nil, false, err
	}
	if int64(len(data)) > limit {
		return nil, true, storage.ErrUnsafe
	}
	return data, true, nil
}

func (d document) Replace(data []byte) error {
	ctx, cancel := op()
	defer cancel()
	return d.t.db.write(ctx, func(q querier) error {
		_, err := q.Exec(ctx, `INSERT INTO tenant_documents (tenant, name, data) VALUES ($1, $2, $3)
			ON CONFLICT (tenant, name) DO UPDATE SET data = excluded.data, updated_at = now()`, d.t.key, d.name, data)
		return err
	})
}

// Key returns the tenant's key, storing a random one on first use. Racing
// first calls store exactly one.
func (t tenant) Key(name string) (kerberos.Key, error) {
	ctx, cancel := op()
	defer cancel()
	var fresh kerberos.Key
	if _, err := rand.Read(fresh[:]); err != nil {
		return kerberos.Key{}, err
	}
	if err := t.db.write(ctx, func(q querier) error {
		_, err := q.Exec(ctx, `INSERT INTO tenant_keys (tenant, name, key) VALUES ($1, $2, $3) ON CONFLICT DO NOTHING`, t.key, name, fresh[:])
		return err
	}); err != nil {
		return kerberos.Key{}, err
	}
	var stored []byte
	if err := t.db.pool.QueryRow(ctx, `SELECT key FROM tenant_keys WHERE tenant = $1 AND name = $2`, t.key, name).Scan(&stored); err != nil {
		return kerberos.Key{}, err
	}
	var key kerberos.Key
	copy(key[:], stored)
	return key, nil
}

// Lock takes the tenant's session advisory lock, which another process
// sharing the database cannot take until this one releases it or exits.
func (t tenant) Lock() (func(), error) { return t.db.Lock("tenant/" + t.key) }

// Lock takes a named session advisory lock on this process's lock
// connection.
func (db *DB) Lock(name string) (func(), error) {
	db.lockMu.Lock()
	defer db.lockMu.Unlock()
	ctx, cancel := op()
	defer cancel()
	if db.lost != nil {
		return nil, db.lost
	}
	if db.held[name] {
		return nil, fmt.Errorf("postgres: %s is already locked by this process", name)
	}
	if db.lock == nil {
		conn, err := db.pool.Acquire(context.Background())
		if err != nil {
			return nil, err
		}
		db.lock = conn
	}
	var ok bool
	if err := db.lock.QueryRow(ctx, `SELECT pg_try_advisory_lock(hashtextextended('quetzal/' || $1, 0))`, name).Scan(&ok); err != nil {
		return nil, err
	}
	if !ok {
		return nil, fmt.Errorf("postgres: %s is in use by another Quetzal process", name)
	}
	db.held[name] = true
	if db.stop == nil {
		db.stop = make(chan struct{})
		go db.watch(db.stop)
	}
	return func() {
		db.lockMu.Lock()
		defer db.lockMu.Unlock()
		if db.lock == nil || !db.held[name] {
			return
		}
		ctx, cancel := op()
		defer cancel()
		_, _ = db.lock.Exec(ctx, `SELECT pg_advisory_unlock(hashtextextended('quetzal/' || $1, 0))`, name)
		delete(db.held, name)
	}, nil
}

// News is a title's news items in news_items (docs/admin-api.md).
func (db *DB) News(game string) storage.News { return news{db, game} }

type news struct {
	db   *DB
	game string
}

func (n news) List() ([]storage.NewsItem, error) {
	ctx, cancel := op()
	defer cancel()
	rows, err := n.db.pool.Query(ctx, `SELECT id, locale, published, body, updated_at, updated_by FROM news_items WHERE game = $1 ORDER BY id`, n.game)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var list []storage.NewsItem
	for rows.Next() {
		var item storage.NewsItem
		var published *time.Time
		var by *string
		if err := rows.Scan(&item.ID, &item.Locale, &published, &item.Body, &item.UpdatedAt, &by); err != nil {
			return nil, err
		}
		if published != nil {
			item.Published = *published
		}
		if by != nil {
			item.UpdatedBy = *by
		}
		list = append(list, item)
	}
	return list, rows.Err()
}

func (n news) Put(item storage.NewsItem) (storage.NewsItem, error) {
	ctx, cancel := op()
	defer cancel()
	var published *time.Time
	if !item.Published.IsZero() {
		day := item.Published
		published = &day
	}
	var by *string
	if item.UpdatedBy != "" {
		by = &item.UpdatedBy
	}
	err := n.db.write(ctx, func(q querier) error {
		return q.QueryRow(ctx, `INSERT INTO news_items (game, id, locale, published, body, updated_by) VALUES ($1, $2, $3, $4, $5, $6)
			ON CONFLICT (game, id) DO UPDATE SET locale = excluded.locale, published = excluded.published, body = excluded.body,
			updated_at = now(), updated_by = excluded.updated_by RETURNING updated_at`,
			n.game, item.ID, item.Locale, published, item.Body, by).Scan(&item.UpdatedAt)
	})
	return item, err
}

func (n news) Delete(id string) (bool, error) {
	ctx, cancel := op()
	defer cancel()
	var found bool
	err := n.db.write(ctx, func(q querier) error {
		tag, err := q.Exec(ctx, `DELETE FROM news_items WHERE game = $1 AND id = $2`, n.game, id)
		found = tag.RowsAffected() > 0
		return err
	})
	return found, err
}
