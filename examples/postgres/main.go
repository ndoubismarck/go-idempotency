// Command postgres stores idempotency keys in PostgreSQL, next to your data.
// The store creates its table on startup.
//
//	docker run -d --rm -p 5432:5432 -e POSTGRES_PASSWORD=postgres postgres:16
//	POSTGRES_URL='postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable' \
//	  go run ./examples/postgres
//
//	curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: abc123' -d '{"amount":100}'
//	curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: abc123' -d '{"amount":100}'  # replayed
package main

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	_ "github.com/lib/pq"

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/store/postgres"
)

var seq atomic.Int64

func main() {
	url := os.Getenv("POSTGRES_URL")
	if url == "" {
		url = "postgres://postgres:postgres@localhost:5432/postgres?sslmode=disable"
	}
	db, err := sql.Open("postgres", url)
	if err != nil {
		log.Fatal(err)
	}
	defer db.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		log.Fatalf("postgres: %v", err)
	}

	store, err := postgres.New(db, postgres.WithTable("example_idempotency_keys"))
	if err != nil {
		log.Fatal(err)
	}

	mw := idempotency.New(store, idempotency.WithRequiredKey(true))

	mux := http.NewServeMux()
	mux.HandleFunc("POST /payments", func(w http.ResponseWriter, r *http.Request) {
		id := fmt.Sprintf("pay_%d", seq.Add(1))
		log.Printf("created %s", id)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"id":%q}`+"\n", id)
	})

	log.Println("listening on :8080")
	log.Fatal(http.ListenAndServe(":8080", mw.Handler(mux)))
}
