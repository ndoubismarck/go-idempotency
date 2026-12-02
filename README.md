# go-idempotency

**Idempotency-Key middleware for Go HTTP APIs.** Make HTTP requests safe to retry, so a network timeout or a double-click never charges a customer twice or creates a duplicate order.

[![Go Reference](https://pkg.go.dev/badge/github.com/ndoubismarck/go-idempotency.svg)](https://pkg.go.dev/github.com/ndoubismarck/go-idempotency)
[![CI](https://github.com/ndoubismarck/go-idempotency/actions/workflows/ci.yml/badge.svg)](https://github.com/ndoubismarck/go-idempotency/actions/workflows/ci.yml)
[![Go Report Card](https://goreportcard.com/badge/github.com/ndoubismarck/go-idempotency)](https://goreportcard.com/report/github.com/ndoubismarck/go-idempotency)
[![License: MIT](https://img.shields.io/badge/License-MIT-blue.svg)](LICENSE)

**Docs:** <https://ndoubismarck.github.io/go-idempotency/>

- Works with plain `net/http`, chi, gorilla/mux, Gin and Echo
- Stores: in-memory, Redis (single, Cluster, Sentinel) and PostgreSQL (any `database/sql` driver)
- Follows the IETF [Idempotency-Key HTTP header draft](https://datatracker.ietf.org/doc/draft-ietf-httpapi-idempotency-key-header/)
- Zero dependencies in the core; each store and adapter is its own module
- Safe under concurrency: exactly one request runs per key, even across many servers

## The problem

A client sends `POST /payments`. Your server charges the card, but the response is lost to a timeout. The client retries, and the customer is charged twice.

With an idempotency key, the client sends the same `Idempotency-Key` header on every retry. The first request runs; every retry gets the original response back without running your handler again.

## Install

```sh
go get github.com/ndoubismarck/go-idempotency
```

Requires Go 1.22 or later.

## Quickstart

```go
package main

import (
	"net/http"

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/store/memory"
)

func main() {
	store := memory.New()
	defer store.Close()

	mw := idempotency.New(store)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /payments", createPayment)

	http.ListenAndServe(":8080", mw.Handler(mux))
}
```

Try it with the runnable example in [`examples/basic`](examples/basic):

```sh
go run ./examples/basic

curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: 8e03978e' -d '{"amount":100}'
curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: 8e03978e' -d '{"amount":100}'
# second response: same body, plus "Idempotent-Replayed: true"
```

More runnable programs, each with `curl` commands in its header comment:

| Example | Shows |
|---|---|
| [`examples/basic`](examples/basic) | the minimal setup with the in-memory store |
| [`examples/scoped`](examples/scoped) | per-user key scoping, custom error format, store error logging |
| [`examples/gin`](examples/gin) | Gin adapter |
| [`examples/echo`](examples/echo) | Echo adapter, including replayed handler errors |
| [`examples/redis`](examples/redis) | Redis store shared by several instances |
| [`examples/postgres`](examples/postgres) | PostgreSQL store |
| [`examples/options`](examples/options) | every option on its own route: required key, cacheable, methods, header, fingerprint, in-progress 409 |

## How it works

For every protected request (`POST` and `PATCH` by default) that carries an `Idempotency-Key` header, the middleware fingerprints the request (method, path, query and body) and checks the store:

| Situation | Result |
|---|---|
| First time this key is seen | Handler runs; response is stored |
| Same key, same request, finished | Stored response is replayed with `Idempotent-Replayed: true` |
| Same key, same request, still running | `409 Conflict` with `Retry-After` |
| Same key, different request | `422 Unprocessable Entity` |
| Handler returns 5xx or panics | Nothing is stored; the key is released so the client can retry |
| No key on the request | Passes through unprotected (or `400` with `WithRequiredKey(true)`) |
| Store unreachable | `503 Service Unavailable`; the handler does not run |

Errors produced by the middleware use [RFC 9457 Problem Details](https://www.rfc-editor.org/rfc/rfc9457) (`application/problem+json`). Replace them with `WithErrorWriter`.

## Stores

| Store | Import | Use it for |
|---|---|---|
| Memory | `github.com/ndoubismarck/go-idempotency/store/memory` | Tests, local development, single-instance services |
| Redis | `github.com/ndoubismarck/go-idempotency/store/redis` | Multiple instances; fast; automatic expiry |
| PostgreSQL | `github.com/ndoubismarck/go-idempotency/store/postgres` | Multiple instances; no extra infrastructure if you already run Postgres |

Each store is its own Go module, so using Redis never pulls in a Postgres driver. See [docs/stores.md](docs/stores.md) for setup.

```go
// Redis
client := redis.NewClient(&redis.Options{Addr: "localhost:6379"})
store := idemredis.New(client)

// PostgreSQL (any database/sql driver)
db, _ := sql.Open("pgx", os.Getenv("DATABASE_URL"))
store, _ := postgres.New(db)
store.Migrate(ctx)
```

## Frameworks

```go
// net/http, chi, gorilla/mux: use the standard middleware
handler := mw.Handler(router)

// Gin
router.Use(idemgin.Middleware(mw))  // github.com/ndoubismarck/go-idempotency/adapters/idemgin

// Echo
e.Use(idemecho.Middleware(mw))      // github.com/ndoubismarck/go-idempotency/adapters/idemecho
```

Use the Echo adapter rather than `echo.WrapMiddleware`: Echo renders handler errors after middleware finishes, so `WrapMiddleware` would store an empty 200 instead of the real error. See [docs/frameworks.md](docs/frameworks.md).

## Configuration

```go
mw := idempotency.New(store,
	idempotency.WithTTL(24*time.Hour),           // how long responses are replayable
	idempotency.WithLockTimeout(30*time.Second), // above your slowest handler
	idempotency.WithKeyScope(userIDFromRequest), // per-user keys (recommended)
)
```

| Option | Default | Purpose |
|---|---|---|
| `WithTTL` | 24h | How long completed responses are kept for replay |
| `WithLockTimeout` | 30s | How long a key stays locked while running; frees the key after a crash |
| `WithKeyScope` | none | Namespace keys per user or client so they can't collide |
| `WithMethods` | POST, PATCH | Which HTTP methods are protected |
| `WithRequiredKey` | false | Reject protected requests without a key (`400`) |
| `WithHeader` | `Idempotency-Key` | Header that carries the key |
| `WithCacheable` | status < 500 | Which response statuses are stored |
| `WithMaxBodySize` | 1 MiB | Larger request bodies get `413` |
| `WithMaxResponseSize` | 1 MiB | Larger responses are sent but not stored |
| `WithFingerprint` | method + path + query + body | Custom request fingerprint |
| `WithErrorWriter` | Problem Details JSON | Custom error responses |
| `WithStoreErrorHandler` | none | Callback for store failures the client never sees, such as a response that couldn't be saved. Good place to log or count them |

### Scope keys per user

In a multi-user API, two customers could send the same key. Scope keys so they never collide, and register the middleware after your authentication middleware:

```go
idempotency.WithKeyScope(func(r *http.Request) string {
	return auth.UserID(r.Context())
})
```

## Guidance for API clients

- Generate a fresh random key (a UUID v4 works) for each new operation, and reuse it for every retry of that operation.
- Retry on network errors, `409` (after `Retry-After`) and `5xx`. Don't retry `422`; it means the key was reused for a different request.
- Keys are replayable for the configured TTL (24 hours by default).

## Guarantees and limits

- **One execution per key** while the record is live, across all instances sharing a Redis or Postgres store.
- **Crash safety:** if a server dies mid-request, the key unlocks after `WithLockTimeout` and the client's retry runs the handler again. If your handler has side effects outside your database, make them safe to repeat, or keep the lock timeout comfortably above your slowest request.
- **Streaming responses** (server-sent events, very large downloads) work, but are only stored up to `WithMaxResponseSize`.
- **Not a replacement for database constraints.** Unique indexes are still the last line of defence.

More detail in [docs/how-it-works.md](docs/how-it-works.md).

## FAQ

**How is this different from a unique constraint in my database?**
A constraint rejects the duplicate with an error. Idempotency returns the *original* response, so the client can't tell a retry from the first attempt, which is what a client recovering from a timeout needs.

**Does it work behind a load balancer?**
Yes, with the Redis or Postgres store. The memory store is per-process.

**Can I write my own store?**
Yes. Implement the three-method `Store` interface and run the shared conformance suite in [`storetest`](storetest) against it. See [docs/stores.md](docs/stores.md#writing-your-own-store).

## Contributing

Issues and pull requests are welcome. See [CONTRIBUTING.md](CONTRIBUTING.md) for how to run the tests, and [SECURITY.md](SECURITY.md) if you think you've found a vulnerability.

## License

[MIT](LICENSE)
