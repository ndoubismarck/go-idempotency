package idempotency

import (
	"crypto/sha256"
	"encoding/hex"
	"net/http"
)

// FingerprintFunc computes a fingerprint of a request. Two requests with the
// same idempotency key but different fingerprints are treated as a conflict.
// body is the full request body, already read by the middleware.
type FingerprintFunc func(r *http.Request, body []byte) string

// DefaultFingerprint hashes the request method, path, query string and body
// with SHA-256.
func DefaultFingerprint(r *http.Request, body []byte) string {
	h := sha256.New()
	h.Write([]byte(r.Method))
	h.Write([]byte{0})
	h.Write([]byte(r.URL.Path))
	h.Write([]byte{0})
	h.Write([]byte(r.URL.RawQuery))
	h.Write([]byte{0})
	h.Write(body)
	return hex.EncodeToString(h.Sum(nil))
}
