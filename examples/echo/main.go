// Command echo runs a payments API on Echo with the idempotency middleware.
// Handler errors are stored and replayed too.
//
//	go run ./examples/echo
//
//	curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: abc123' -d '{"amount":100}'
//	curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: abc123' -d '{"amount":100}'  # replayed
//	curl -i -X POST localhost:8080/payments -H 'Idempotency-Key: bad'    -d '{"amount":-5}'   # 400, replayed on retry
package main

import (
	"fmt"
	"log"
	"net/http"
	"sync/atomic"

	"github.com/labstack/echo/v4"
	"github.com/labstack/echo/v4/middleware"

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/adapters/idemecho"
	"github.com/ndoubismarck/go-idempotency/store/memory"
)

var seq atomic.Int64

func main() {
	store := memory.New()
	defer store.Close()

	e := echo.New()
	e.HideBanner = true
	// Use idemecho.Middleware, not echo.WrapMiddleware(mw.Handler).
	e.Use(middleware.Recover(), idemecho.Middleware(idempotency.New(store, idempotency.WithRequiredKey(true))))

	e.POST("/payments", func(c echo.Context) error {
		var req struct {
			Amount int `json:"amount"`
		}
		if err := c.Bind(&req); err != nil || req.Amount <= 0 {
			return echo.NewHTTPError(http.StatusBadRequest, "amount must be a positive number")
		}
		id := fmt.Sprintf("pay_%d", seq.Add(1))
		log.Printf("charged %d for %s", req.Amount, id)
		return c.JSON(http.StatusCreated, map[string]any{"id": id, "amount": req.Amount})
	})

	log.Fatal(e.Start(":8080"))
}
