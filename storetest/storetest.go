// Package storetest provides a conformance test suite for idempotency.Store
// implementations. Every store in this project runs it, and third-party
// stores can use it too:
//
//	func TestMyStore(t *testing.T) {
//		storetest.Run(t, func(t *testing.T) idempotency.Store {
//			return mystore.New(...)
//		})
//	}
//
// The suite uses real time with short TTLs (tens of milliseconds), so it works
// against networked stores such as Redis and Postgres.
package storetest

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ndoubismarck/go-idempotency"
)

// Factory returns a store for one subtest. It may return the same store each
// time; the suite uses unique keys per subtest.
type Factory func(t *testing.T) idempotency.Store

var keySeq atomic.Int64

func newKey(t *testing.T) string {
	return fmt.Sprintf("storetest:%s:%d:%d", t.Name(), time.Now().UnixNano(), keySeq.Add(1))
}

const (
	long  = time.Minute
	short = 50 * time.Millisecond
	wait  = 150 * time.Millisecond
)

func sampleResponse() idempotency.Response {
	return idempotency.Response{
		StatusCode: http.StatusCreated,
		Header:     http.Header{"Content-Type": {"application/json"}, "X-Multi": {"a", "b"}},
		Body:       []byte(`{"id":"pay_123"}`),
	}
}

// Run executes the conformance suite against stores created by newStore.
func Run(t *testing.T, newStore Factory) {
	t.Helper()
	ctx := context.Background()

	t.Run("LockAcquiresNewKey", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		rec, ok, err := s.Lock(ctx, key, "fp", "tok", long)
		must(t, err)
		if !ok || rec != nil {
			t.Fatalf("Lock on new key: acquired=%v rec=%v, want true, nil", ok, rec)
		}
	})

	t.Run("LockReturnsInProgressRecord", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		lock(t, s, key, "fp1", "tok1", long)
		rec, ok, err := s.Lock(ctx, key, "fp2", "tok2", long)
		must(t, err)
		if ok {
			t.Fatal("second Lock acquired a held key")
		}
		if rec == nil || rec.Status != idempotency.StatusInProgress || rec.Fingerprint != "fp1" {
			t.Fatalf("got %+v, want in-progress record with fingerprint fp1", rec)
		}
	})

	t.Run("CompleteThenReplay", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		lock(t, s, key, "fp", "tok", long)
		must(t, s.Complete(ctx, key, "tok", sampleResponse(), long))

		rec, ok, err := s.Lock(ctx, key, "fp", "tok2", long)
		must(t, err)
		if ok || rec == nil || rec.Status != idempotency.StatusCompleted || rec.Response == nil {
			t.Fatalf("got acquired=%v rec=%+v, want completed record", ok, rec)
		}
		want, got := sampleResponse(), *rec.Response
		if got.StatusCode != want.StatusCode || string(got.Body) != string(want.Body) {
			t.Fatalf("response = %d %q, want %d %q", got.StatusCode, got.Body, want.StatusCode, want.Body)
		}
		if got.Header.Get("Content-Type") != "application/json" || len(got.Header.Values("X-Multi")) != 2 {
			t.Fatalf("headers not preserved: %v", got.Header)
		}
	})

	t.Run("CompleteWithWrongTokenFails", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		lock(t, s, key, "fp", "tok", long)
		if err := s.Complete(ctx, key, "other", sampleResponse(), long); !errors.Is(err, idempotency.ErrLockLost) {
			t.Fatalf("err = %v, want ErrLockLost", err)
		}
	})

	t.Run("CompleteMissingKeyFails", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		if err := s.Complete(ctx, key, "tok", sampleResponse(), long); !errors.Is(err, idempotency.ErrLockLost) {
			t.Fatalf("err = %v, want ErrLockLost", err)
		}
	})

	t.Run("UnlockFreesKey", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		lock(t, s, key, "fp", "tok", long)
		must(t, s.Unlock(ctx, key, "tok"))
		lock(t, s, key, "fp", "tok2", long)
	})

	t.Run("UnlockWithWrongTokenFails", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		lock(t, s, key, "fp", "tok", long)
		if err := s.Unlock(ctx, key, "other"); !errors.Is(err, idempotency.ErrLockLost) {
			t.Fatalf("err = %v, want ErrLockLost", err)
		}
	})

	t.Run("UnlockCompletedKeyFails", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		lock(t, s, key, "fp", "tok", long)
		must(t, s.Complete(ctx, key, "tok", sampleResponse(), long))
		if err := s.Unlock(ctx, key, "tok"); !errors.Is(err, idempotency.ErrLockLost) {
			t.Fatalf("err = %v, want ErrLockLost", err)
		}
	})

	t.Run("ExpiredLockCanBeTakenOver", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		lock(t, s, key, "fp", "old", short)
		time.Sleep(wait)
		lock(t, s, key, "fp", "new", long)
		if err := s.Complete(ctx, key, "old", sampleResponse(), long); !errors.Is(err, idempotency.ErrLockLost) {
			t.Fatalf("stale Complete err = %v, want ErrLockLost", err)
		}
		must(t, s.Complete(ctx, key, "new", sampleResponse(), long))
	})

	t.Run("CompletedRecordExpires", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		lock(t, s, key, "fp", "tok", long)
		must(t, s.Complete(ctx, key, "tok", sampleResponse(), short))
		time.Sleep(wait)
		lock(t, s, key, "fp", "tok2", long)
	})

	t.Run("KeysAreIndependent", func(t *testing.T) {
		s := newStore(t)
		lock(t, s, newKey(t), "fp", "a", long)
		lock(t, s, newKey(t), "fp", "b", long)
	})

	t.Run("ConcurrentLockHasOneWinner", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		const n = 50
		var wins atomic.Int32
		var wg sync.WaitGroup
		errs := make(chan error, n)
		for i := 0; i < n; i++ {
			wg.Add(1)
			go func(i int) {
				defer wg.Done()
				_, ok, err := s.Lock(ctx, key, "fp", fmt.Sprintf("tok%d", i), long)
				if err != nil {
					errs <- err
					return
				}
				if ok {
					wins.Add(1)
				}
			}(i)
		}
		wg.Wait()
		close(errs)
		for err := range errs {
			t.Fatal(err)
		}
		if got := wins.Load(); got != 1 {
			t.Fatalf("%d goroutines acquired the lock, want exactly 1", got)
		}
	})

	t.Run("ReturnedRecordIsACopy", func(t *testing.T) {
		s, key := newStore(t), newKey(t)
		lock(t, s, key, "fp", "tok", long)
		must(t, s.Complete(ctx, key, "tok", sampleResponse(), long))
		rec, _, err := s.Lock(ctx, key, "fp", "x", long)
		must(t, err)
		rec.Response.Body[0] = 'X'
		rec.Response.Header.Set("Content-Type", "changed")
		rec2, _, err := s.Lock(ctx, key, "fp", "y", long)
		must(t, err)
		if rec2.Response.Body[0] == 'X' || rec2.Response.Header.Get("Content-Type") == "changed" {
			t.Fatal("mutating a returned record changed the stored record")
		}
	})
}

func lock(t *testing.T, s idempotency.Store, key, fp, tok string, ttl time.Duration) {
	t.Helper()
	_, ok, err := s.Lock(context.Background(), key, fp, tok, ttl)
	must(t, err)
	if !ok {
		t.Fatalf("Lock(%q) was not acquired", key)
	}
}

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}
