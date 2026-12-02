package idempotency

import (
	"encoding/json"
	"net/http"
)

// ErrorWriter writes an error response produced by the middleware itself
// (not by your handler).
type ErrorWriter func(w http.ResponseWriter, r *http.Request, status int, title, detail string)

// DefaultErrorWriter writes an RFC 9457 Problem Details JSON body.
func DefaultErrorWriter(w http.ResponseWriter, r *http.Request, status int, title, detail string) {
	w.Header().Set("Content-Type", "application/problem+json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(map[string]any{
		"type":   "about:blank",
		"title":  title,
		"status": status,
		"detail": detail,
	})
}
