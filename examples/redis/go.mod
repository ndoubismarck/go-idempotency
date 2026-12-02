module github.com/ndoubismarck/go-idempotency/examples/redis

go 1.22

require (
	github.com/ndoubismarck/go-idempotency v0.1.0
	github.com/ndoubismarck/go-idempotency/store/redis v0.0.0
	github.com/redis/go-redis/v9 v9.7.3
)

require (
	github.com/cespare/xxhash/v2 v2.2.0 // indirect
	github.com/dgryski/go-rendezvous v0.0.0-20200823014737-9f7001d12a5f // indirect
)

replace (
	github.com/ndoubismarck/go-idempotency => ../..
	github.com/ndoubismarck/go-idempotency/store/redis => ../../store/redis
)
