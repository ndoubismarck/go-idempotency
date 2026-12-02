package idempotency

import (
	"context"
	"errors"
	"net/http"
	"time"
)

// Status is the state of a stored idempotency record.
type Status int

const (
	// StatusInProgress means the first request holding the key is still running.
	StatusInProgress Status = iota + 1
	// StatusCompleted means the response has been stored and can be replayed.
	StatusCompleted
)

// Response is a captured HTTP response that can be replayed.
type Response struct {
	StatusCode int
	Header     http.Header
	Body       []byte
}

// Record is the stored state for one idempotency key.
type Record struct {
	Key         string
	Fingerprint string
	Token       string // identifies the request currently holding the lock
	Status      Status
	Response    *Response // nil while in progress
	CreatedAt   time.Time
	ExpiresAt   time.Time
}

// ErrLockLost is returned by Complete or Unlock when the key is no longer held
// by the given token, for example because the lock expired and another request
// took it over.
var ErrLockLost = errors.New("idempotency: lock lost")

// Store persists idempotency records. Implementations must be safe for
// concurrent use, and Lock must be atomic: when several requests race for the
// same key, exactly one of them may acquire it.
//
// Expired records (ExpiresAt in the past) must be treated as absent.
type Store interface {
	// Lock tries to create an in-progress record for key that expires after
	// lockTTL. If no live record exists, it creates one and returns
	// (nil, true, nil). If a live record exists, it returns it unchanged with
	// acquired set to false.
	Lock(ctx context.Context, key, fingerprint, token string, lockTTL time.Duration) (existing *Record, acquired bool, err error)

	// Complete stores resp for key, marks it completed and sets it to expire
	// after ttl. It returns ErrLockLost if key is not held by token.
	Complete(ctx context.Context, key, token string, resp Response, ttl time.Duration) error

	// Unlock deletes the in-progress record for key so the request can be
	// retried. It returns ErrLockLost if key is not held by token.
	Unlock(ctx context.Context, key, token string) error
}
