// Package memory provides an in-memory idempotency.Store.
//
// It is meant for tests, local development and single-instance services.
// Records are lost on restart and are not shared between processes; use the
// Redis or Postgres store when you run more than one instance.
package memory

import (
	"context"
	"net/http"
	"sync"
	"time"

	"github.com/ndoubismarck/go-idempotency"
)

// Store is an in-memory idempotency.Store. Create one with New and stop its
// background cleanup with Close.
type Store struct {
	mu      sync.Mutex
	records map[string]*idempotency.Record
	now     func() time.Time
	stop    chan struct{}
	once    sync.Once
}

// Option configures a Store.
type Option func(*config)

type config struct {
	cleanupInterval time.Duration
	now             func() time.Time
}

// WithCleanupInterval sets how often expired records are removed.
// Zero disables the background cleanup. Default: 1 minute.
func WithCleanupInterval(d time.Duration) Option { return func(c *config) { c.cleanupInterval = d } }

// WithClock replaces the time source. Useful in tests.
func WithClock(now func() time.Time) Option { return func(c *config) { c.now = now } }

// New returns an empty Store.
func New(opts ...Option) *Store {
	c := config{cleanupInterval: time.Minute, now: time.Now}
	for _, opt := range opts {
		opt(&c)
	}
	s := &Store{
		records: make(map[string]*idempotency.Record),
		now:     c.now,
		stop:    make(chan struct{}),
	}
	if c.cleanupInterval > 0 {
		go s.cleanup(c.cleanupInterval)
	}
	return s
}

// Close stops the background cleanup. It is safe to call more than once.
func (s *Store) Close() error {
	s.once.Do(func() { close(s.stop) })
	return nil
}

// Lock implements idempotency.Store.
func (s *Store) Lock(_ context.Context, key, fingerprint, token string, lockTTL time.Duration) (*idempotency.Record, bool, error) {
	s.mu.Lock()
	defer s.mu.Unlock()

	now := s.now()
	if rec, ok := s.records[key]; ok && now.Before(rec.ExpiresAt) {
		return clone(rec), false, nil
	}
	s.records[key] = &idempotency.Record{
		Key:         key,
		Fingerprint: fingerprint,
		Token:       token,
		Status:      idempotency.StatusInProgress,
		CreatedAt:   now,
		ExpiresAt:   now.Add(lockTTL),
	}
	return nil, true, nil
}

// Complete implements idempotency.Store.
func (s *Store) Complete(_ context.Context, key, token string, resp idempotency.Response, ttl time.Duration) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.records[key]
	if !ok || rec.Token != token || rec.Status != idempotency.StatusInProgress {
		return idempotency.ErrLockLost
	}
	r := cloneResponse(resp)
	rec.Response = &r
	rec.Status = idempotency.StatusCompleted
	rec.ExpiresAt = s.now().Add(ttl)
	return nil
}

// Unlock implements idempotency.Store.
func (s *Store) Unlock(_ context.Context, key, token string) error {
	s.mu.Lock()
	defer s.mu.Unlock()

	rec, ok := s.records[key]
	if !ok || rec.Token != token || rec.Status != idempotency.StatusInProgress {
		return idempotency.ErrLockLost
	}
	delete(s.records, key)
	return nil
}

func (s *Store) cleanup(interval time.Duration) {
	t := time.NewTicker(interval)
	defer t.Stop()
	for {
		select {
		case <-s.stop:
			return
		case <-t.C:
			s.mu.Lock()
			now := s.now()
			for k, rec := range s.records {
				if !now.Before(rec.ExpiresAt) {
					delete(s.records, k)
				}
			}
			s.mu.Unlock()
		}
	}
}

func clone(rec *idempotency.Record) *idempotency.Record {
	c := *rec
	if rec.Response != nil {
		r := cloneResponse(*rec.Response)
		c.Response = &r
	}
	return &c
}

func cloneResponse(r idempotency.Response) idempotency.Response {
	return idempotency.Response{
		StatusCode: r.StatusCode,
		Header:     http.Header(r.Header).Clone(),
		Body:       append([]byte(nil), r.Body...),
	}
}
