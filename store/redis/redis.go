// Package redis provides a Redis-backed idempotency.Store using go-redis v9.
//
// It works with a single Redis server, Redis Cluster and Sentinel through
// redis.UniversalClient, and is safe to share between many app instances.
// Each idempotency key is stored as one Redis hash, and every state change
// runs as a Lua script, so locking is atomic. Expiry uses Redis's own key
// TTLs, so no cleanup job is needed.
//
// The package is named redis, like go-redis itself, so import it with an
// alias when you use both in one file:
//
//	import (
//		"github.com/redis/go-redis/v9"
//		idemredis "github.com/ndoubismarck/go-idempotency/store/redis"
//	)
//
//	client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
//	st := idemredis.New(client)
package redis

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strconv"
	"time"

	"github.com/ndoubismarck/go-idempotency"
	goredis "github.com/redis/go-redis/v9"
)

// DefaultPrefix is prepended to every key unless changed with WithPrefix.
const DefaultPrefix = "idempotency:"

// Store is a Redis-backed idempotency.Store. Create one with New.
type Store struct {
	client goredis.UniversalClient
	prefix string
}

// Option configures a Store.
type Option func(*Store)

// WithPrefix sets the key prefix, for example to share one Redis between
// several services. Default: "idempotency:".
func WithPrefix(prefix string) Option { return func(s *Store) { s.prefix = prefix } }

// New returns a Store that uses client. The caller owns client and is
// responsible for closing it.
func New(client goredis.UniversalClient, opts ...Option) *Store {
	if client == nil {
		panic("idempotency/redis: nil client")
	}
	s := &Store{client: client, prefix: DefaultPrefix}
	for _, opt := range opts {
		opt(s)
	}
	return s
}

// Hash fields. status is "1" (in progress) or "2" (completed).
const (
	fieldFingerprint = "fp"
	fieldToken       = "token"
	fieldStatus      = "status"
	fieldCreated     = "created"
	fieldResponse    = "resp"
)

// lockScript returns {} when the lock was acquired, or {pttl, field, value, ...}
// for an existing live record.
var lockScript = goredis.NewScript(`
if redis.call('EXISTS', KEYS[1]) == 1 then
	local out = redis.call('HGETALL', KEYS[1])
	table.insert(out, 1, redis.call('PTTL', KEYS[1]))
	return out
end
redis.call('HSET', KEYS[1], 'fp', ARGV[1], 'token', ARGV[2], 'status', '1', 'created', ARGV[4])
redis.call('PEXPIRE', KEYS[1], ARGV[3])
return {}
`)

var completeScript = goredis.NewScript(`
if redis.call('HGET', KEYS[1], 'token') ~= ARGV[1] or redis.call('HGET', KEYS[1], 'status') ~= '1' then
	return 0
end
redis.call('HSET', KEYS[1], 'status', '2', 'resp', ARGV[2])
redis.call('PEXPIRE', KEYS[1], ARGV[3])
return 1
`)

var unlockScript = goredis.NewScript(`
if redis.call('HGET', KEYS[1], 'token') ~= ARGV[1] or redis.call('HGET', KEYS[1], 'status') ~= '1' then
	return 0
end
redis.call('DEL', KEYS[1])
return 1
`)

// storedResponse is the JSON form of a response inside the hash.
type storedResponse struct {
	StatusCode int         `json:"s"`
	Header     http.Header `json:"h,omitempty"`
	Body       []byte      `json:"b,omitempty"`
}

// Lock implements idempotency.Store.
func (s *Store) Lock(ctx context.Context, key, fingerprint, token string, lockTTL time.Duration) (*idempotency.Record, bool, error) {
	now := time.Now()
	res, err := lockScript.Run(ctx, s.client, []string{s.prefix + key},
		fingerprint, token, ms(lockTTL), strconv.FormatInt(now.UnixMilli(), 10)).Slice()
	if err != nil {
		return nil, false, fmt.Errorf("idempotency/redis: lock: %w", err)
	}
	if len(res) == 0 {
		return nil, true, nil
	}
	rec, err := decodeRecord(key, res, now)
	if err != nil {
		return nil, false, err
	}
	return rec, false, nil
}

// Complete implements idempotency.Store.
func (s *Store) Complete(ctx context.Context, key, token string, resp idempotency.Response, ttl time.Duration) error {
	data, err := json.Marshal(storedResponse{StatusCode: resp.StatusCode, Header: resp.Header, Body: resp.Body})
	if err != nil {
		return fmt.Errorf("idempotency/redis: encode response: %w", err)
	}
	ok, err := completeScript.Run(ctx, s.client, []string{s.prefix + key}, token, data, ms(ttl)).Int()
	if err != nil {
		return fmt.Errorf("idempotency/redis: complete: %w", err)
	}
	if ok == 0 {
		return idempotency.ErrLockLost
	}
	return nil
}

// Unlock implements idempotency.Store.
func (s *Store) Unlock(ctx context.Context, key, token string) error {
	ok, err := unlockScript.Run(ctx, s.client, []string{s.prefix + key}, token).Int()
	if err != nil {
		return fmt.Errorf("idempotency/redis: unlock: %w", err)
	}
	if ok == 0 {
		return idempotency.ErrLockLost
	}
	return nil
}

func decodeRecord(key string, res []any, now time.Time) (*idempotency.Record, error) {
	pttl, ok := res[0].(int64)
	if !ok || len(res)%2 == 0 {
		return nil, errors.New("idempotency/redis: unexpected lock script reply")
	}
	fields := make(map[string]string, (len(res)-1)/2)
	for i := 1; i+1 < len(res); i += 2 {
		k, _ := res[i].(string)
		v, _ := res[i+1].(string)
		fields[k] = v
	}

	rec := &idempotency.Record{
		Key:         key,
		Fingerprint: fields[fieldFingerprint],
		Token:       fields[fieldToken],
		Status:      idempotency.StatusInProgress,
	}
	if pttl > 0 {
		rec.ExpiresAt = now.Add(time.Duration(pttl) * time.Millisecond)
	}
	if created, err := strconv.ParseInt(fields[fieldCreated], 10, 64); err == nil {
		rec.CreatedAt = time.UnixMilli(created)
	}
	if fields[fieldStatus] == "2" {
		var sr storedResponse
		if err := json.Unmarshal([]byte(fields[fieldResponse]), &sr); err != nil {
			return nil, fmt.Errorf("idempotency/redis: decode response: %w", err)
		}
		rec.Status = idempotency.StatusCompleted
		rec.Response = &idempotency.Response{StatusCode: sr.StatusCode, Header: sr.Header, Body: sr.Body}
	}
	return rec, nil
}

// ms converts d to whole milliseconds, at least 1, for PEXPIRE.
func ms(d time.Duration) int64 {
	if n := d.Milliseconds(); n > 0 {
		return n
	}
	return 1
}
