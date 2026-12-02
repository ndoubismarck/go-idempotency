// Command redis stores idempotency keys in Redis, so several instances of the
// same service share them. Start two copies on different ports and send the
// same key to both: the second answers from Redis with a replay.
//
//	docker run -d --rm -p 6379:6379 redis:7
//	REDIS_ADDR=localhost:6379 PORT=8080 go run ./examples/redis
//	REDIS_ADDR=localhost:6379 PORT=8081 go run ./examples/redis
//
//	curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: abc123' -d '{"amount":100}'
//	curl -i -X POST localhost:8081/payments -H 'Idempotency-Key: abc123' -d '{"amount":100}'  # replayed
package main

import (
	"context"
	"fmt"
	"log"
	"net/http"
	"os"
	"sync/atomic"
	"time"

	goredis "github.com/redis/go-redis/v9"

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/store/redis"
)

var seq atomic.Int64

func getenv(key, def string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return def
}

func main() {
	client := goredis.NewClient(&goredis.Options{Addr: getenv("REDIS_ADDR", "localhost:6379")})
	defer client.Close()

	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if err := client.Ping(ctx).Err(); err != nil {
		log.Fatalf("redis: %v", err)
	}

	port := getenv("PORT", "8080")
	mw := idempotency.New(redis.New(client, redis.WithPrefix("example:idem:")),
		idempotency.WithRequiredKey(true),
		idempotency.WithStoreErrorHandler(func(r *http.Request, op string, err error) {
			log.Printf("idempotency %s failed: %v", op, err)
		}),
	)

	mux := http.NewServeMux()
	mux.HandleFunc("POST /payments", func(w http.ResponseWriter, r *http.Request) {
		id := fmt.Sprintf("pay_%s_%d", port, seq.Add(1))
		log.Printf(":%s handled request, created %s", port, id)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusCreated)
		fmt.Fprintf(w, `{"id":%q,"handled_by":%q}`+"\n", id, ":"+port)
	})

	log.Printf("listening on :%s", port)
	log.Fatal(http.ListenAndServe(":"+port, mw.Handler(mux)))
}
