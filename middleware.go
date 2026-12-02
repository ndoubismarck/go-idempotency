package idempotency

import (
	"bytes"
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"time"
)

// Defaults used by New.
const (
	DefaultHeader          = "Idempotency-Key"
	DefaultTTL             = 24 * time.Hour
	DefaultLockTimeout     = 30 * time.Second
	DefaultMaxKeyLength    = 255
	DefaultMaxBodySize     = 1 << 20 // 1 MiB
	DefaultMaxResponseSize = 1 << 20 // 1 MiB
	ReplayedHeader         = "Idempotent-Replayed"
)

// Middleware enforces idempotency for incoming requests. Create one with New.
type Middleware struct {
	store           Store
	header          string
	ttl             time.Duration
	lockTimeout     time.Duration
	methods         map[string]bool
	required        bool
	maxKeyLength    int
	maxBodySize     int64
	maxResponseSize int64
	fingerprint     FingerprintFunc
	scope           func(*http.Request) string
	cacheable       func(status int) bool
	writeError      ErrorWriter
	onStoreError    func(r *http.Request, op string, err error)
}

// Option configures a Middleware.
type Option func(*Middleware)

// WithHeader sets the request header that carries the key. Default: Idempotency-Key.
func WithHeader(name string) Option { return func(m *Middleware) { m.header = name } }

// WithTTL sets how long completed responses are kept for replay. Default: 24h.
func WithTTL(d time.Duration) Option { return func(m *Middleware) { m.ttl = d } }

// WithLockTimeout sets how long a key stays locked while its first request is
// running. If the process crashes, the key becomes usable again after this
// timeout. Set it above your longest handler duration. Default: 30s.
func WithLockTimeout(d time.Duration) Option { return func(m *Middleware) { m.lockTimeout = d } }

// WithMethods sets which HTTP methods are protected. Default: POST, PATCH.
func WithMethods(methods ...string) Option {
	return func(m *Middleware) {
		m.methods = make(map[string]bool, len(methods))
		for _, method := range methods {
			m.methods[method] = true
		}
	}
}

// WithRequiredKey rejects protected requests that have no key with 400.
// By default, requests without a key pass through unprotected.
func WithRequiredKey(required bool) Option { return func(m *Middleware) { m.required = required } }

// WithMaxBodySize limits the request body size read for fingerprinting.
// Larger requests get 413. Default: 1 MiB.
func WithMaxBodySize(n int64) Option { return func(m *Middleware) { m.maxBodySize = n } }

// WithMaxResponseSize limits the response size that is stored for replay.
// Larger responses are sent normally but not stored, so a retry runs the
// handler again. Default: 1 MiB.
func WithMaxResponseSize(n int64) Option { return func(m *Middleware) { m.maxResponseSize = n } }

// WithFingerprint replaces the request fingerprint function.
func WithFingerprint(f FingerprintFunc) Option { return func(m *Middleware) { m.fingerprint = f } }

// WithKeyScope namespaces keys, for example per user or API client, so two
// clients sending the same key don't collide. Strongly recommended for
// multi-user APIs.
//
//	idempotency.WithKeyScope(func(r *http.Request) string {
//		return userIDFromContext(r.Context())
//	})
func WithKeyScope(f func(*http.Request) string) Option { return func(m *Middleware) { m.scope = f } }

// WithCacheable decides which response status codes are stored. Responses
// that are not stored release the key so the client can retry.
// Default: every status below 500.
func WithCacheable(f func(status int) bool) Option { return func(m *Middleware) { m.cacheable = f } }

// WithErrorWriter replaces how the middleware writes its own error responses.
func WithErrorWriter(f ErrorWriter) Option { return func(m *Middleware) { m.writeError = f } }

// WithStoreErrorHandler registers a callback for store failures the client
// never sees: a response that could not be saved after the handler ran, or a
// lock that could not be released. op is "complete" or "unlock". Without it
// these errors are dropped, and a retry just runs the handler again.
//
// A lost lock (ErrLockLost) is expected when a handler outlives the lock
// timeout, so it is not reported.
func WithStoreErrorHandler(f func(r *http.Request, op string, err error)) Option {
	return func(m *Middleware) { m.onStoreError = f }
}

// New returns a Middleware that stores responses in store.
func New(store Store, opts ...Option) *Middleware {
	if store == nil {
		panic("idempotency: nil store")
	}
	m := &Middleware{
		store:           store,
		header:          DefaultHeader,
		ttl:             DefaultTTL,
		lockTimeout:     DefaultLockTimeout,
		methods:         map[string]bool{http.MethodPost: true, http.MethodPatch: true},
		maxKeyLength:    DefaultMaxKeyLength,
		maxBodySize:     DefaultMaxBodySize,
		maxResponseSize: DefaultMaxResponseSize,
		fingerprint:     DefaultFingerprint,
		cacheable:       func(status int) bool { return status < 500 },
		writeError:      DefaultErrorWriter,
	}
	for _, opt := range opts {
		opt(m)
	}
	return m
}

// Handler wraps next with idempotency protection.
func (m *Middleware) Handler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !m.methods[r.Method] {
			next.ServeHTTP(w, r)
			return
		}

		key := r.Header.Get(m.header)
		if key == "" {
			if m.required {
				m.writeError(w, r, http.StatusBadRequest, "Missing idempotency key",
					fmt.Sprintf("The %s header is required for this request.", m.header))
				return
			}
			next.ServeHTTP(w, r)
			return
		}
		if len(key) > m.maxKeyLength {
			m.writeError(w, r, http.StatusBadRequest, "Invalid idempotency key",
				fmt.Sprintf("The %s header must be at most %d characters.", m.header, m.maxKeyLength))
			return
		}

		body, err := readBody(r, m.maxBodySize)
		if err != nil {
			if errors.Is(err, errBodyTooLarge) {
				m.writeError(w, r, http.StatusRequestEntityTooLarge, "Request body too large",
					fmt.Sprintf("Request bodies are limited to %d bytes.", m.maxBodySize))
				return
			}
			m.writeError(w, r, http.StatusBadRequest, "Unreadable request body", err.Error())
			return
		}

		storeKey := key
		if m.scope != nil {
			storeKey = scopedKey(m.scope(r), key)
		}
		fp := m.fingerprint(r, body)
		token := newToken()

		existing, acquired, err := m.store.Lock(r.Context(), storeKey, fp, token, m.lockTimeout)
		if err != nil {
			m.writeError(w, r, http.StatusServiceUnavailable, "Idempotency store unavailable",
				"The request could not be checked for duplicates. Please retry.")
			return
		}
		if !acquired {
			m.handleExisting(w, r, existing, fp)
			return
		}

		m.runAndStore(w, r, next, storeKey, token)
	})
}

func (m *Middleware) handleExisting(w http.ResponseWriter, r *http.Request, rec *Record, fp string) {
	switch {
	case rec.Fingerprint != fp:
		m.writeError(w, r, http.StatusUnprocessableEntity, "Idempotency key reused",
			"This idempotency key was already used with a different request.")
	case rec.Status == StatusInProgress || rec.Response == nil:
		w.Header().Set("Retry-After", "1")
		m.writeError(w, r, http.StatusConflict, "Request in progress",
			"A request with this idempotency key is still being processed.")
	default:
		replay(w, *rec.Response)
	}
}

func (m *Middleware) runAndStore(w http.ResponseWriter, r *http.Request, next http.Handler, key, token string) {
	// Keep storing even if the client disconnects mid-request.
	ctx := context.WithoutCancel(r.Context())
	rec := &recorder{ResponseWriter: w, maxBody: m.maxResponseSize}

	defer func() {
		if p := recover(); p != nil {
			m.unlock(ctx, r, key, token)
			panic(p)
		}
	}()

	next.ServeHTTP(rec, r)

	resp := rec.response()
	if rec.overflow || !m.cacheable(resp.StatusCode) {
		m.unlock(ctx, r, key, token)
		return
	}
	// ErrLockLost means the lock expired and another request took over;
	// that request's result wins, so there is nothing more to do.
	if err := m.store.Complete(ctx, key, token, resp, m.ttl); err != nil {
		m.reportStoreError(r, "complete", err)
	}
}

func (m *Middleware) unlock(ctx context.Context, r *http.Request, key, token string) {
	if err := m.store.Unlock(ctx, key, token); err != nil {
		m.reportStoreError(r, "unlock", err)
	}
}

func (m *Middleware) reportStoreError(r *http.Request, op string, err error) {
	if m.onStoreError == nil || errors.Is(err, ErrLockLost) {
		return
	}
	m.onStoreError(r, op, err)
}

// scopedKey joins scope and key without ambiguity. A plain "scope:key" would
// let scope "a" with key "b:c" collide with scope "a:b" with key "c".
func scopedKey(scope, key string) string {
	return strconv.Itoa(len(scope)) + ":" + scope + ":" + key
}

func replay(w http.ResponseWriter, resp Response) {
	h := w.Header()
	for k, v := range resp.Header {
		h[k] = append([]string(nil), v...)
	}
	h.Set(ReplayedHeader, "true")
	w.WriteHeader(resp.StatusCode)
	_, _ = w.Write(resp.Body)
}

var errBodyTooLarge = errors.New("idempotency: request body too large")

// readBody reads the full body (up to limit) and restores it for the handler.
func readBody(r *http.Request, limit int64) ([]byte, error) {
	if r.Body == nil || r.Body == http.NoBody {
		return nil, nil
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, limit+1))
	_ = r.Body.Close()
	if err != nil {
		return nil, err
	}
	if int64(len(body)) > limit {
		return nil, errBodyTooLarge
	}
	r.Body = io.NopCloser(bytes.NewReader(body))
	return body, nil
}

func newToken() string {
	b := make([]byte, 16)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}
