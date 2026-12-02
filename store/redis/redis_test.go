package redis_test

import (
	"context"
	"os"
	"testing"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ndoubismarck/go-idempotency"
	idemredis "github.com/ndoubismarck/go-idempotency/store/redis"
	"github.com/ndoubismarck/go-idempotency/storetest"
)

// Set REDIS_URL (for example redis://localhost:6379/0) to run these tests.
func newClient(t *testing.T) *goredis.Client {
	t.Helper()
	url := os.Getenv("REDIS_URL")
	if url == "" {
		t.Skip("REDIS_URL not set; skipping Redis tests")
	}
	opts, err := goredis.ParseURL(url)
	if err != nil {
		t.Fatal(err)
	}
	c := goredis.NewClient(opts)
	if err := c.Ping(context.Background()).Err(); err != nil {
		t.Fatalf("cannot reach Redis at %s: %v", url, err)
	}
	t.Cleanup(func() { c.Close() })
	return c
}

func TestConformance(t *testing.T) {
	c := newClient(t)
	storetest.Run(t, func(t *testing.T) idempotency.Store {
		return idemredis.New(c, idemredis.WithPrefix("idemtest:"))
	})
}

func TestPrefixIsApplied(t *testing.T) {
	c := newClient(t)
	ctx := context.Background()
	st := idemredis.New(c, idemredis.WithPrefix("custom-prefix:"))
	if _, ok, err := st.Lock(ctx, "prefix-check", "fp", "tok", 60e9); err != nil || !ok {
		t.Fatalf("lock: ok=%v err=%v", ok, err)
	}
	defer st.Unlock(ctx, "prefix-check", "tok")
	if n := c.Exists(ctx, "custom-prefix:prefix-check").Val(); n != 1 {
		t.Fatal("record not stored under the configured prefix")
	}
}

func TestNewPanicsOnNilClient(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("New(nil) should panic")
		}
	}()
	idemredis.New(nil)
}
