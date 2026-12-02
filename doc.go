// Package idempotency provides net/http middleware that makes non-idempotent
// requests safe to retry, using the Idempotency-Key
// HTTP header.
//
// When a client sends a request with an Idempotency-Key header, the middleware:
//
//   - runs the handler once and stores its response (status, headers, body);
//   - replays the stored response for any retry with the same key and the
//     same request, adding the header "Idempotent-Replayed: true";
//   - rejects a retry with the same key but a different request (422);
//   - rejects a retry that arrives while the first request is still running (409).
//
// Responses are stored in a [Store]. This module ships a zero-dependency
// in-memory store in the store/memory package; Redis and Postgres stores live
// in their own modules so you only pull the dependencies you use.
//
// Basic usage:
//
//	st := memory.New()
//	defer st.Close()
//
//	mw := idempotency.New(st)
//	http.ListenAndServe(":8080", mw.Handler(mux))
package idempotency
