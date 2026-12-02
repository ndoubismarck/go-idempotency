// Command scoped shows a multi-user API: keys are scoped per user, the
// middleware's own errors use the API's JSON format, and store failures are
// logged.
//
//	go run ./examples/scoped
//
//	# Alice and Bob can use the same key without colliding:
//	curl -i -X POST localhost:8080/orders -H 'X-User: alice' -H 'Idempotency-Key: k1' -d '{"item":"book"}'
//	curl -i -X POST localhost:8080/orders -H 'X-User: bob'   -H 'Idempotency-Key: k1' -d '{"item":"pen"}'
//	# Alice retries: replayed, no second order.
//	curl -i -X POST localhost:8080/orders -H 'X-User: alice' -H 'Idempotency-Key: k1' -d '{"item":"book"}'
//	# No key: 400 in the API's own error format.
//	curl -i -X POST localhost:8080/orders -H 'X-User: alice' -d '{"item":"book"}'
package main

import (
	"encoding/json"
	"fmt"
	"log"
	"net/http"
	"sync/atomic"
	"time"

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/store/memory"
)

var orderSeq atomic.Int64

// authenticate stands in for real authentication. It must run before the
// idempotency middleware so the scope function can see the user.
func authenticate(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("X-User") == "" {
			http.Error(w, `{"error":{"message":"unauthenticated"}}`, http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

func createOrder(w http.ResponseWriter, r *http.Request) {
	id := fmt.Sprintf("order_%d", orderSeq.Add(1))
	log.Printf("created %s for %s", id, r.Header.Get("X-User"))
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	json.NewEncoder(w).Encode(map[string]string{"id": id, "user": r.Header.Get("X-User")})
}

func main() {
	store := memory.New()
	defer store.Close()

	mw := idempotency.New(store,
		idempotency.WithTTL(24*time.Hour),
		idempotency.WithRequiredKey(true),
		idempotency.WithKeyScope(func(r *http.Request) string { return r.Header.Get("X-User") }),
		idempotency.WithErrorWriter(func(w http.ResponseWriter, r *http.Request, status int, title, detail string) {
			w.Header().Set("Content-Type", "application/json")
			w.WriteHeader(status)
			json.NewEncoder(w).Encode(map[string]any{"error": map[string]any{"code": status, "message": title, "detail": detail}})
		}),
		idempotency.WithStoreErrorHandler(func(r *http.Request, op string, err error) {
			log.Printf("idempotency store: %s failed: %v", op, err)
		}),
	)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /orders", createOrder)

	log.Println("listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", authenticate(mw.Handler(mux))))
}
