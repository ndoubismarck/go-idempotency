// Package idemecho adapts the idempotency middleware for the Echo web framework.
//
//	mw := idempotency.New(store)
//	e := echo.New()
//	e.Use(middleware.Recover(), idemecho.Middleware(mw))
//
// Use this instead of echo.WrapMiddleware(mw.Handler). Echo renders errors
// returned by handlers after all middleware has finished, so with
// WrapMiddleware an error response would be missed and an empty 200 stored
// in its place. This adapter renders handler errors immediately, inside the
// middleware, so the real error response is what gets stored and replayed.
//
// Register it after your authentication middleware if you use
// idempotency.WithKeyScope with a user ID taken from the request context.
package idemecho

import (
	"net/http"

	"github.com/labstack/echo/v4"
	"github.com/ndoubismarck/go-idempotency"
)

// Middleware returns an Echo middleware that applies m to every request.
func Middleware(m *idempotency.Middleware) echo.MiddlewareFunc {
	return func(next echo.HandlerFunc) echo.HandlerFunc {
		return func(c echo.Context) error {
			original := c.Response()

			m.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				c.SetRequest(r)
				c.SetResponse(echo.NewResponse(w, c.Echo()))
				defer c.SetResponse(original)

				if err := next(c); err != nil {
					c.Error(err)
				}
			})).ServeHTTP(original, c.Request())

			return nil
		}
	}
}
