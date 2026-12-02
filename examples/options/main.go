// Command options is one server where each route uses a different middleware
// option, so you can try every behavior with curl.
//
//	go run ./examples/options
//
// WithRequiredKey: a missing key is rejected with 400.
//
//	curl -i -X POST localhost:8080/required -d '{}'
//	curl -i -X POST localhost:8080/required -H 'Idempotency-Key: k1' -d '{}'
//
// WithCacheable: the first call fails with 500 and is not stored, so the same
// key can be retried. The retry succeeds, and a third call is replayed.
//
//	curl -i -X POST localhost:8080/flaky -H 'Idempotency-Key: k1' -d '{}'   # 500
//	curl -i -X POST localhost:8080/flaky -H 'Idempotency-Key: k1' -d '{}'   # 201
//	curl -i -X POST localhost:8080/flaky -H 'Idempotency-Key: k1' -d '{}'   # 201, replayed
//
// WithMethods: only PUT is protected here. The second PUT is replayed; POST is not.
//
//	curl -i -X PUT  localhost:8080/items/1 -H 'Idempotency-Key: k1' -d '{}'
//	curl -i -X PUT  localhost:8080/items/1 -H 'Idempotency-Key: k1' -d '{}'
//	curl -i -X POST localhost:8080/items/1 -H 'Idempotency-Key: k1' -d '{}'
//
// WithHeader: the key comes from X-Request-ID instead of Idempotency-Key.
//
//	curl -i -X POST localhost:8080/header -H 'X-Request-ID: r1' -d '{}'
//	curl -i -X POST localhost:8080/header -H 'X-Request-ID: r1' -d '{}'
//
// WithFingerprint: only the path is compared, so the body may change between
// retries. With the default fingerprint the second call would be 422.
//
//	curl -i -X POST localhost:8080/loose -H 'Idempotency-Key: k1' -d '{"amount":100}'
//	curl -i -X POST localhost:8080/loose -H 'Idempotency-Key: k1' -d '{"amount":999}'
//
// In progress: the handler takes 5 seconds. A second request with the same key
// while the first is running gets 409 and Retry-After.
//
//	curl -i -X POST localhost:8080/slow -H 'Idempotency-Key: k1' -d '{}' &
//	curl -i -X POST localhost:8080/slow -H 'Idempotency-Key: k1' -d '{}'
package main

import (
	"fmt"
	"log"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/store/memory"
)

var seq atomic.Int64

// created answers 201 with a new id. The id changes on every real run of the
// handler, so a replayed response is easy to spot: it repeats the old id.
func created(w http.ResponseWriter, r *http.Request) {
	id := seq.Add(1)
	log.Printf("handler ran: %s %s -> id %d", r.Method, r.URL.Path, id)
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	fmt.Fprintf(w, `{"id":%d}`+"\n", id)
}

// newMW builds a middleware for one route. Keys are scoped by path so the
// same key can be tried on every route without the routes interfering.
func newMW(store idempotency.Store, opts ...idempotency.Option) *idempotency.Middleware {
	scope := idempotency.WithKeyScope(func(r *http.Request) string { return r.URL.Path })
	return idempotency.New(store, append([]idempotency.Option{scope}, opts...)...)
}

func main() {
	store := memory.New()
	defer store.Close()

	mux := http.NewServeMux()

	mux.Handle("POST /required", newMW(store,
		idempotency.WithRequiredKey(true),
	).Handler(http.HandlerFunc(created)))

	var flakyCalls atomic.Int64
	mux.Handle("POST /flaky", newMW(store).Handler(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			if flakyCalls.Add(1) == 1 {
				http.Error(w, `{"error":"temporary failure"}`, http.StatusInternalServerError)
				return
			}
			created(w, r)
		})))

	mux.Handle("/items/", newMW(store,
		idempotency.WithMethods(http.MethodPut),
	).Handler(http.HandlerFunc(created)))

	mux.Handle("POST /header", newMW(store,
		idempotency.WithHeader("X-Request-ID"),
	).Handler(http.HandlerFunc(created)))

	mux.Handle("POST /loose", newMW(store,
		idempotency.WithFingerprint(func(r *http.Request, body []byte) string { return r.URL.Path }),
	).Handler(http.HandlerFunc(created)))

	mux.Handle("POST /slow", newMW(store).Handler(http.HandlerFunc(
		func(w http.ResponseWriter, r *http.Request) {
			time.Sleep(5 * time.Second)
			created(w, r)
		})))

	log.Println("listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", mux))
}
