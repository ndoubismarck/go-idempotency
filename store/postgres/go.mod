module github.com/ndoubismarck/go-idempotency/store/postgres

go 1.22

require github.com/ndoubismarck/go-idempotency v0.0.0

require github.com/lib/pq v1.12.3

// Local development only. Removed at release time, when the require above
// points at a tagged version of the core module.
replace github.com/ndoubismarck/go-idempotency => ../..
