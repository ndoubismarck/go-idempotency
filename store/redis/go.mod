module github.com/ndoubismarck/go-idempotency/store/redis

go 1.22

require (
	github.com/ndoubismarck/go-idempotency v0.0.0
	github.com/redis/go-redis/v9 v9.7.3
)

require (
	github.com/cespare/xxhash/v2 v2.2.0 // indirect
	github.com/dgryski/go-rendezvous v0.0.0-20200823014737-9f7001d12a5f // indirect
)

// Local development only. Removed at release time, when the require above
// points at a tagged version of the core module.
replace github.com/ndoubismarck/go-idempotency => ../..
