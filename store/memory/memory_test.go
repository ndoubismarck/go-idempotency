package memory_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/store/memory"
	"github.com/ndoubismarck/go-idempotency/storetest"
)

func TestConformance(t *testing.T) {
	storetest.Run(t, func(t *testing.T) idempotency.Store {
		s := memory.New()
		t.Cleanup(func() { s.Close() })
		return s
	})
}

func TestCleanupRemovesExpiredRecords(t *testing.T) {
	var mu sync.Mutex
	now := time.Unix(1000, 0)
	clock := func() time.Time { mu.Lock(); defer mu.Unlock(); return now }

	s := memory.New(memory.WithClock(clock), memory.WithCleanupInterval(5*time.Millisecond))
	defer s.Close()
	ctx := context.Background()

	if _, ok, _ := s.Lock(ctx, "k", "fp", "tok", time.Second); !ok {
		t.Fatal("lock not acquired")
	}
	mu.Lock()
	now = now.Add(2 * time.Second)
	mu.Unlock()
	time.Sleep(50 * time.Millisecond)

	// After cleanup the old token no longer exists.
	if err := s.Unlock(ctx, "k", "tok"); err != idempotency.ErrLockLost {
		t.Fatalf("err = %v, want ErrLockLost after cleanup", err)
	}
}

func TestCloseIsIdempotent(t *testing.T) {
	s := memory.New()
	s.Close()
	s.Close()
}
