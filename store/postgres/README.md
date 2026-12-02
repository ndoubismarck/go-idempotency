# go-idempotency PostgreSQL store

PostgreSQL-backed store for [go-idempotency](https://github.com/ndoubismarck/go-idempotency). Works with any `database/sql` driver, including pgx and lib/pq.

```sh
go get github.com/ndoubismarck/go-idempotency/store/postgres
```

```go
store, err := postgres.New(db)
err = store.Migrate(ctx)
go store.RunCleanup(ctx, 10*time.Minute)
mw := idempotency.New(store)
```

See [docs/stores.md](https://github.com/ndoubismarck/go-idempotency/blob/main/docs/stores.md#postgresql).
