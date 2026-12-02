module github.com/ndoubismarck/go-idempotency/examples/postgres

go 1.22

require (
	github.com/lib/pq v1.12.3
	github.com/ndoubismarck/go-idempotency v0.1.0
	github.com/ndoubismarck/go-idempotency/store/postgres v0.0.0
)

replace (
	github.com/ndoubismarck/go-idempotency => ../..
	github.com/ndoubismarck/go-idempotency/store/postgres => ../../store/postgres
)
