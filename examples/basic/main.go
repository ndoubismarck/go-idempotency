// Command basic runs a small payments API protected by the idempotency
// middleware, using the in-memory store.
//
//	go run ./examples/basic
//
//	curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: abc123' -d '{"amount":100}'
//	curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: abc123' -d '{"amount":100}'  # replayed
//	curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: abc123' -d '{"amount":999}'  # 422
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

var paymentSeq atomic.Int64

func createPayment(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Amount int `json:"amount"`
	}
	if err := json.NewDecoder(r.Body).Decode(&req); err != nil || req.Amount <= 0 {
		http.Error(w, `{"error":"amount must be a positive number"}`, http.StatusBadRequest)
		return
	}

	// Pretend to charge a card. Without idempotency, a retry would charge again.
	id := fmt.Sprintf("pay_%d", paymentSeq.Add(1))
	log.Printf("charged %d for %s", req.Amount, id)

	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusCreated)
	if err := json.NewEncoder(w).Encode(map[string]any{"id": id, "amount": req.Amount}); err != nil {
		log.Printf("write response: %v", err)
	}
}

func main() {
	store := memory.New()
	defer store.Close()

	mw := idempotency.New(store,
		idempotency.WithTTL(24*time.Hour),
		idempotency.WithRequiredKey(true),
	)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /payments", createPayment)

	log.Println("listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", mw.Handler(mux)))
}
