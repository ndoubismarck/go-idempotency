package postgres_test

import (
	"context"
	"database/sql"
	"os"
	"strings"
	"testing"
	"time"

	_ "github.com/lib/pq" // test driver; the store works with any database/sql driver

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/store/postgres"
	"github.com/ndoubismarck/go-idempotency/storetest"
)

// Set POSTGRES_URL (for example postgres://postgres@localhost:5432/postgres?sslmode=disable)
// to run these tests.
func newStore(t *testing.T, opts ...postgres.Option) (*postgres.Store, *sql.DB) {
	t.Helper()
	url := os.Getenv("POSTGRES_URL")
	if url == "" {
		t.Skip("POSTGRES_URL not set; skipping Postgres tests")
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { db.Close() })
	st, err := postgres.New(db, opts...)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	return st, db
}

func TestConformance(t *testing.T) {
	st, _ := newStore(t, postgres.WithTable("idempotency_conformance"))
	storetest.Run(t, func(t *testing.T) idempotency.Store { return st })
}

func TestMigrateIsRepeatable(t *testing.T) {
	st, _ := newStore(t, postgres.WithTable("idempotency_migrate"))
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatalf("second Migrate failed: %v", err)
	}
}

func TestDeleteExpired(t *testing.T) {
	st, db := newStore(t, postgres.WithTable("idempotency_cleanup"))
	ctx := context.Background()
	if _, ok, err := st.Lock(ctx, "cleanup-"+t.Name(), "fp", "tok", time.Millisecond); err != nil || !ok {
		t.Fatalf("lock: ok=%v err=%v", ok, err)
	}
	time.Sleep(20 * time.Millisecond)
	if _, err := st.DeleteExpired(ctx); err != nil {
		t.Fatal(err)
	}
	var n int
	if err := db.QueryRowContext(ctx,
		`SELECT count(*) FROM idempotency_cleanup WHERE expires_at <= now()`).Scan(&n); err != nil {
		t.Fatal(err)
	}
	if n != 0 {
		t.Fatalf("%d expired rows remain after DeleteExpired", n)
	}
}

func TestRunCleanupStopsOnCancel(t *testing.T) {
	st, _ := newStore(t, postgres.WithTable("idempotency_cleanup"))
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan struct{})
	go func() { st.RunCleanup(ctx, 5*time.Millisecond); close(done) }()
	time.Sleep(20 * time.Millisecond)
	cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("RunCleanup did not stop after cancel")
	}
}

func TestSchemaQualifiedTable(t *testing.T) {
	_, db := newStore(t, postgres.WithTable("idempotency_conformance"))
	if _, err := db.Exec(`CREATE SCHEMA IF NOT EXISTS idemtest`); err != nil {
		t.Fatal(err)
	}
	st, err := postgres.New(db, postgres.WithTable("idemtest.keys"))
	if err != nil {
		t.Fatal(err)
	}
	if err := st.Migrate(context.Background()); err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(st.Schema(), "idemtest_keys_expires_at_idx") {
		t.Fatal("index name should be derived from the qualified table name")
	}
}

func TestNewValidation(t *testing.T) {
	if _, err := postgres.New(nil); err == nil {
		t.Fatal("New(nil) should fail")
	}
	db, _ := sql.Open("postgres", "postgres://invalid")
	defer db.Close()
	for _, name := range []string{"bad name", "x;DROP TABLE y", "1table", "a.b.c"} {
		if _, err := postgres.New(db, postgres.WithTable(name)); err == nil {
			t.Fatalf("WithTable(%q) should be rejected", name)
		}
	}
}
