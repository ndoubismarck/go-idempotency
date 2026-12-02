# Stores

All stores implement the same three-method `idempotency.Store` interface and pass the same conformance suite, so they behave identically.

## Memory

```go
import "github.com/ndoubismarck/go-idempotency/store/memory"

store := memory.New(memory.WithCleanupInterval(time.Minute))
defer store.Close()
```

- Part of the core module; no extra dependencies.
- Records live in one process and are lost on restart. Use it for tests, local development and single-instance services.
- `Close()` stops the background sweeper.

## Redis

```sh
go get github.com/ndoubismarck/go-idempotency/store/redis
```

```go
import (
	"github.com/redis/go-redis/v9"
	idemredis "github.com/ndoubismarck/go-idempotency/store/redis"
)

client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
store := idemredis.New(client, idemredis.WithPrefix("payments-api:idem:"))
```

- Accepts any `redis.UniversalClient`: single server, Cluster or Sentinel.
- One Redis hash per key; every state change is a Lua script, so it's atomic.
- Expiry uses Redis TTLs, so there is no cleanup job.
- `WithPrefix` (default `idempotency:`) lets several services share one Redis.
- The package is named `redis` like go-redis, so import it with an alias.
- You own the client and close it yourself.

## PostgreSQL

```sh
go get github.com/ndoubismarck/go-idempotency/store/postgres
```

```go
import (
	"database/sql"

	_ "github.com/jackc/pgx/v5/stdlib" // or any other database/sql Postgres driver
	"github.com/ndoubismarck/go-idempotency/store/postgres"
)

db, _ := sql.Open("pgx", os.Getenv("DATABASE_URL"))
store, err := postgres.New(db, postgres.WithTable("idempotency_keys"))
if err != nil { ... }

if err := store.Migrate(ctx); err != nil { ... }
go store.RunCleanup(ctx, 10*time.Minute)
```

- Uses `database/sql`, so any driver works. With an existing `pgxpool`, use `stdlib.OpenDBFromPool(pool)`.
- Locking is a single `INSERT ... ON CONFLICT` statement; Postgres serializes concurrent attempts.
- All expiry checks use the database clock, so app servers with drifting clocks agree.
- **Migrations:** call `Migrate(ctx)`, or copy the SQL from `Schema()` into your own migration tool (goose, golang-migrate, Atlas, ...).
- **Cleanup:** expired rows are ignored automatically. `DeleteExpired(ctx)` or `RunCleanup(ctx, interval)` frees the space. Running cleanup on several instances at once is safe.
- `WithTable` accepts schema-qualified names such as `api.idempotency_keys`.

## Writing your own store

Implement the interface:

```go
type Store interface {
	Lock(ctx context.Context, key, fingerprint, token string, lockTTL time.Duration) (existing *Record, acquired bool, err error)
	Complete(ctx context.Context, key, token string, resp Response, ttl time.Duration) error
	Unlock(ctx context.Context, key, token string) error
}
```

Rules:

- `Lock` must be atomic: of several concurrent callers for one key, exactly one acquires it.
- Expired records count as absent, including when taking over an expired lock.
- `Complete` and `Unlock` return `idempotency.ErrLockLost` when the key isn't held by `token` in the in-progress state.
- Returned records must be copies; callers may modify them.

Then run the conformance suite:

```go
import "github.com/ndoubismarck/go-idempotency/storetest"

func TestMyStore(t *testing.T) {
	storetest.Run(t, func(t *testing.T) idempotency.Store {
		return mystore.New(...)
	})
}
```

It uses real time with short TTLs, so it works against networked databases.
