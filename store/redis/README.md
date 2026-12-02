# go-idempotency Redis store

Redis-backed store for [go-idempotency](https://github.com/ndoubismarck/go-idempotency). Works with a single server, Cluster and Sentinel.

```sh
go get github.com/ndoubismarck/go-idempotency/store/redis
```

```go
client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
store := idemredis.New(client)
mw := idempotency.New(store)
```

See [docs/stores.md](https://github.com/ndoubismarck/go-idempotency/blob/main/docs/stores.md#redis).
