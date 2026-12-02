// Package idemgin adapts the idempotency middleware for the Gin web framework.
//
//	mw := idempotency.New(store)
//	router := gin.New()
//	router.Use(gin.Recovery(), idemgin.Middleware(mw))
//
// Register it after your authentication middleware if you use
// idempotency.WithKeyScope with a user ID taken from the request context.
package idemgin

import (
	"net/http"

	"github.com/gin-gonic/gin"
	"github.com/ndoubismarck/go-idempotency"
)

// Middleware returns a Gin middleware that applies m to every request.
// Duplicate and rejected requests are answered by the middleware and the rest
// of the handler chain is aborted.
func Middleware(m *idempotency.Middleware) gin.HandlerFunc {
	return func(c *gin.Context) {
		original := c.Writer
		called := false

		m.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			called = true
			c.Request = r
			c.Writer = &writer{ResponseWriter: original, w: w}
			defer func() { c.Writer = original }()
			c.Next()
		})).ServeHTTP(original, c.Request)

		if !called {
			c.Abort()
		}
	}
}

// writer routes the handler's writes through the idempotency recorder while
// keeping Gin's own bookkeeping (Status, Size, Written) on the original writer.
type writer struct {
	gin.ResponseWriter
	w http.ResponseWriter
}

func (w *writer) Header() http.Header { return w.w.Header() }

func (w *writer) WriteHeader(code int) { w.w.WriteHeader(code) }

func (w *writer) Write(b []byte) (int, error) { return w.w.Write(b) }

func (w *writer) WriteString(s string) (int, error) { return w.w.Write([]byte(s)) }

func (w *writer) Flush() {
	if f, ok := w.w.(http.Flusher); ok {
		f.Flush()
	}
}
