// Command gin runs a payments API on Gin with the idempotency middleware.
//
//	go run ./examples/gin
//
//	curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: abc123' -d '{"amount":100}'
//	curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: abc123' -d '{"amount":100}'  # replayed
package main

import (
	"fmt"
	"log"
	"net/http"
	"sync/atomic"

	"github.com/gin-gonic/gin"

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/adapters/idemgin"
	"github.com/ndoubismarck/go-idempotency/store/memory"
)

var seq atomic.Int64

func main() {
	store := memory.New()
	defer store.Close()

	router := gin.New()
	// Put authentication before this line if you use idempotency.WithKeyScope.
	router.Use(gin.Recovery(), idemgin.Middleware(idempotency.New(store, idempotency.WithRequiredKey(true))))

	router.POST("/payments", func(c *gin.Context) {
		var req struct {
			Amount int `json:"amount"`
		}
		if err := c.ShouldBindJSON(&req); err != nil || req.Amount <= 0 {
			c.JSON(http.StatusBadRequest, gin.H{"error": "amount must be a positive number"})
			return
		}
		id := fmt.Sprintf("pay_%d", seq.Add(1))
		log.Printf("charged %d for %s", req.Amount, id)
		c.JSON(http.StatusCreated, gin.H{"id": id, "amount": req.Amount})
	})

	log.Fatal(router.Run(":8080"))
}
