// Package postgres provides a PostgreSQL-backed idempotency.Store.
//
// It uses database/sql, so it works with any Postgres driver: pgx (through
// github.com/jackc/pgx/v5/stdlib, including an existing pgxpool via
// stdlib.OpenDBFromPool), lib/pq, and others. The store itself adds no driver
// dependency to your build.
//
// Locking is a single atomic INSERT ... ON CONFLICT statement, and all expiry
// checks use the database clock, so app servers with skewed clocks agree.
//
// Usage:
//
//	db, _ := sql.Open("pgx", os.Getenv("DATABASE_URL"))
//	st, _ := postgres.New(db)
//	if err := st.Migrate(ctx); err != nil { ... } // or run Schema() in your migrations
//	go st.RunCleanup(ctx, 10*time.Minute)       // remove expired rows
package postgres

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"regexp"
	"strings"
	"time"

	"github.com/ndoubismarck/go-idempotency"
)

// DefaultTable is the table name used unless changed with WithTable.
const DefaultTable = "idempotency_keys"

// Store is a PostgreSQL-backed idempotency.Store. Create one with New.
type Store struct {
	db    *sql.DB
	table string
	q     queries
}

type queries struct {
	lock, get, complete, unlock, deleteExpired string
}

// Option configures a Store.
type Option func(*Store)

// WithTable sets the table name. It may be schema-qualified, such as
// "api.idempotency_keys". Default: "idempotency_keys".
func WithTable(name string) Option { return func(s *Store) { s.table = name } }

var validTable = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*(\.[A-Za-z_][A-Za-z0-9_]*)?$`)

// New returns a Store that uses db. The caller owns db and is responsible for
// closing it. New does not touch the database; call Migrate or apply Schema
// yourself before use.
func New(db *sql.DB, opts ...Option) (*Store, error) {
	if db == nil {
		return nil, errors.New("idempotency/postgres: nil db")
	}
	s := &Store{db: db, table: DefaultTable}
	for _, opt := range opts {
		opt(s)
	}
	if !validTable.MatchString(s.table) {
		return nil, fmt.Errorf("idempotency/postgres: invalid table name %q", s.table)
	}
	s.q = buildQueries(s.table)
	return s, nil
}

// Schema returns the SQL that creates the store's table and index. Use it if
// you manage migrations with your own tool instead of calling Migrate.
func (s *Store) Schema() string {
	index := strings.ReplaceAll(s.table, ".", "_") + "_expires_at_idx"
	return fmt.Sprintf(`CREATE TABLE IF NOT EXISTS %[1]s (
	key         TEXT        PRIMARY KEY,
	fingerprint TEXT        NOT NULL,
	token       TEXT        NOT NULL,
	status      SMALLINT    NOT NULL,
	status_code INTEGER,
	headers     JSONB,
	body        BYTEA,
	created_at  TIMESTAMPTZ NOT NULL,
	expires_at  TIMESTAMPTZ NOT NULL
);
CREATE INDEX IF NOT EXISTS %[2]s ON %[1]s (expires_at);`, s.table, index)
}

// Migrate creates the table and index if they don't exist.
func (s *Store) Migrate(ctx context.Context) error {
	if _, err := s.db.ExecContext(ctx, s.Schema()); err != nil {
		return fmt.Errorf("idempotency/postgres: migrate: %w", err)
	}
	return nil
}

func buildQueries(t string) queries {
	return queries{
		// Inserts a new lock, or takes over an expired record. Returns a row
		// only when the lock was acquired.
		lock: fmt.Sprintf(`
INSERT INTO %[1]s AS t (key, fingerprint, token, status, created_at, expires_at)
VALUES ($1, $2, $3, 1, now(), now() + $4 * interval '1 millisecond')
ON CONFLICT (key) DO UPDATE SET
	fingerprint = EXCLUDED.fingerprint,
	token       = EXCLUDED.token,
	status      = 1,
	status_code = NULL,
	headers     = NULL,
	body        = NULL,
	created_at  = EXCLUDED.created_at,
	expires_at  = EXCLUDED.expires_at
WHERE t.expires_at <= now()
RETURNING token`, t),
		get: fmt.Sprintf(`
SELECT fingerprint, token, status, status_code, headers, body, created_at, expires_at
FROM %s WHERE key = $1 AND expires_at > now()`, t),
		complete: fmt.Sprintf(`
UPDATE %s SET status = 2, status_code = $3, headers = $4, body = $5,
	expires_at = now() + $6 * interval '1 millisecond'
WHERE key = $1 AND token = $2 AND status = 1`, t),
		unlock: fmt.Sprintf(`
DELETE FROM %s WHERE key = $1 AND token = $2 AND status = 1`, t),
		deleteExpired: fmt.Sprintf(`
DELETE FROM %s WHERE expires_at <= now()`, t),
	}
}

// Lock implements idempotency.Store.
func (s *Store) Lock(ctx context.Context, key, fingerprint, token string, lockTTL time.Duration) (*idempotency.Record, bool, error) {
	// A record can expire between the failed insert and the read, so retry a
	// few times. In practice the first attempt almost always settles it.
	for attempt := 0; attempt < 3; attempt++ {
		var got string
		err := s.db.QueryRowContext(ctx, s.q.lock, key, fingerprint, token, ms(lockTTL)).Scan(&got)
		if err == nil {
			return nil, true, nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return nil, false, fmt.Errorf("idempotency/postgres: lock: %w", err)
		}
		rec, err := s.get(ctx, key)
		if err != nil {
			return nil, false, err
		}
		if rec != nil {
			return rec, false, nil
		}
	}
	return nil, false, errors.New("idempotency/postgres: lock: record kept changing, giving up")
}

func (s *Store) get(ctx context.Context, key string) (*idempotency.Record, error) {
	var (
		rec        = idempotency.Record{Key: key}
		status     int16
		statusCode sql.NullInt32
		headers    []byte
		body       []byte
	)
	err := s.db.QueryRowContext(ctx, s.q.get, key).Scan(
		&rec.Fingerprint, &rec.Token, &status, &statusCode, &headers, &body, &rec.CreatedAt, &rec.ExpiresAt)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("idempotency/postgres: read record: %w", err)
	}
	rec.Status = idempotency.Status(status)
	if rec.Status == idempotency.StatusCompleted {
		resp := idempotency.Response{StatusCode: int(statusCode.Int32), Body: body}
		if len(headers) > 0 {
			var h http.Header
			if err := json.Unmarshal(headers, &h); err != nil {
				return nil, fmt.Errorf("idempotency/postgres: decode headers: %w", err)
			}
			resp.Header = h
		}
		rec.Response = &resp
	}
	return &rec, nil
}

// Complete implements idempotency.Store.
func (s *Store) Complete(ctx context.Context, key, token string, resp idempotency.Response, ttl time.Duration) error {
	headers, err := json.Marshal(resp.Header)
	if err != nil {
		return fmt.Errorf("idempotency/postgres: encode headers: %w", err)
	}
	body := resp.Body
	if body == nil {
		body = []byte{}
	}
	res, err := s.db.ExecContext(ctx, s.q.complete, key, token, resp.StatusCode, string(headers), body, ms(ttl))
	if err != nil {
		return fmt.Errorf("idempotency/postgres: complete: %w", err)
	}
	return lockLostIfNone(res)
}

// Unlock implements idempotency.Store.
func (s *Store) Unlock(ctx context.Context, key, token string) error {
	res, err := s.db.ExecContext(ctx, s.q.unlock, key, token)
	if err != nil {
		return fmt.Errorf("idempotency/postgres: unlock: %w", err)
	}
	return lockLostIfNone(res)
}

// DeleteExpired removes expired records and returns how many were deleted.
// Expired records are already ignored by the store; this only frees space.
func (s *Store) DeleteExpired(ctx context.Context) (int64, error) {
	res, err := s.db.ExecContext(ctx, s.q.deleteExpired)
	if err != nil {
		return 0, fmt.Errorf("idempotency/postgres: delete expired: %w", err)
	}
	return res.RowsAffected()
}

// RunCleanup calls DeleteExpired every interval until ctx is cancelled. Run it
// in a goroutine. Running it on several instances at once is safe.
// Errors are ignored and retried on the next tick.
func (s *Store) RunCleanup(ctx context.Context, interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_, _ = s.DeleteExpired(ctx)
		}
	}
}

func lockLostIfNone(res sql.Result) error {
	n, err := res.RowsAffected()
	if err != nil {
		return fmt.Errorf("idempotency/postgres: rows affected: %w", err)
	}
	if n == 0 {
		return idempotency.ErrLockLost
	}
	return nil
}

func ms(d time.Duration) int64 {
	if n := d.Milliseconds(); n > 0 {
		return n
	}
	return 1
}
