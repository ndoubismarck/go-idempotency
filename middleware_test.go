package idempotency_test

import (
	"context"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/store/memory"
)

type harness struct {
	t     *testing.T
	calls atomic.Int32
	h     http.Handler
}

func newHarness(t *testing.T, handler http.HandlerFunc, opts ...idempotency.Option) *harness {
	t.Helper()
	st := memory.New()
	t.Cleanup(func() { st.Close() })
	hn := &harness{t: t}
	hn.h = idempotency.New(st, opts...).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hn.calls.Add(1)
		handler(w, r)
	}))
	return hn
}

func (hn *harness) do(method, key, body string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/payments", strings.NewReader(body))
	if key != "" {
		r.Header.Set("Idempotency-Key", key)
	}
	w := httptest.NewRecorder()
	hn.h.ServeHTTP(w, r)
	return w
}

func created(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("X-Payment", "pay_123")
	w.Header().Set("Date", "Mon, 01 Jan 2024 00:00:00 GMT")
	w.WriteHeader(http.StatusCreated)
	io.WriteString(w, `{"id":"pay_123"}`)
}

func assertCode(t *testing.T, w *httptest.ResponseRecorder, want int) {
	t.Helper()
	if w.Code != want {
		t.Fatalf("status = %d, want %d (body %q)", w.Code, want, w.Body.String())
	}
}

func TestReplaysCompletedResponse(t *testing.T) {
	hn := newHarness(t, created)
	first := hn.do("POST", "k1", `{"amount":10}`)
	second := hn.do("POST", "k1", `{"amount":10}`)

	assertCode(t, first, 201)
	assertCode(t, second, 201)
	if hn.calls.Load() != 1 {
		t.Fatalf("handler ran %d times, want 1", hn.calls.Load())
	}
	if second.Body.String() != `{"id":"pay_123"}` || second.Header().Get("X-Payment") != "pay_123" {
		t.Fatalf("replay mismatch: %q %v", second.Body.String(), second.Header())
	}
	if second.Header().Get(idempotency.ReplayedHeader) != "true" {
		t.Fatal("missing Idempotent-Replayed header on replay")
	}
	if first.Header().Get(idempotency.ReplayedHeader) != "" {
		t.Fatal("first response must not be marked as replayed")
	}
	if second.Header().Get("Date") != "" {
		t.Fatal("stale Date header was replayed")
	}
}

func TestDifferentBodySameKeyIs422(t *testing.T) {
	hn := newHarness(t, created)
	hn.do("POST", "k1", `{"amount":10}`)
	w := hn.do("POST", "k1", `{"amount":99}`)
	assertCode(t, w, 422)
	if ct := w.Header().Get("Content-Type"); ct != "application/problem+json" {
		t.Fatalf("Content-Type = %q, want application/problem+json", ct)
	}
}

func TestInFlightDuplicateIs409(t *testing.T) {
	started, release := make(chan struct{}), make(chan struct{})
	hn := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		close(started)
		<-release
		w.WriteHeader(201)
	})
	done := make(chan struct{})
	go func() { hn.do("POST", "k1", "x"); close(done) }()
	<-started

	w := hn.do("POST", "k1", "x")
	assertCode(t, w, 409)
	if w.Header().Get("Retry-After") == "" {
		t.Fatal("409 should include Retry-After")
	}
	close(release)
	<-done
}

func TestUnprotectedMethodPassesThrough(t *testing.T) {
	hn := newHarness(t, created)
	hn.do("GET", "k1", "")
	hn.do("GET", "k1", "")
	if hn.calls.Load() != 2 {
		t.Fatalf("GET ran %d times, want 2", hn.calls.Load())
	}
}

func TestMissingKeyPassesThroughByDefault(t *testing.T) {
	hn := newHarness(t, created)
	assertCode(t, hn.do("POST", "", "x"), 201)
	assertCode(t, hn.do("POST", "", "x"), 201)
	if hn.calls.Load() != 2 {
		t.Fatalf("handler ran %d times, want 2", hn.calls.Load())
	}
}

func TestRequiredKeyRejectsMissingKey(t *testing.T) {
	hn := newHarness(t, created, idempotency.WithRequiredKey(true))
	assertCode(t, hn.do("POST", "", "x"), 400)
	if hn.calls.Load() != 0 {
		t.Fatal("handler should not run without a key")
	}
}

func TestKeyTooLongIs400(t *testing.T) {
	hn := newHarness(t, created)
	assertCode(t, hn.do("POST", strings.Repeat("a", 256), "x"), 400)
}

func TestBodyTooLargeIs413(t *testing.T) {
	hn := newHarness(t, created, idempotency.WithMaxBodySize(4))
	assertCode(t, hn.do("POST", "k1", "12345"), 413)
}

func TestHandlerStillReceivesBody(t *testing.T) {
	var got string
	hn := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		got = string(b)
	})
	hn.do("POST", "k1", `{"amount":10}`)
	if got != `{"amount":10}` {
		t.Fatalf("handler body = %q", got)
	}
}

func TestServerErrorIsNotStored(t *testing.T) {
	var fail atomic.Bool
	fail.Store(true)
	hn := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(500)
			return
		}
		w.WriteHeader(201)
	})
	assertCode(t, hn.do("POST", "k1", "x"), 500)
	fail.Store(false)
	w := hn.do("POST", "k1", "x")
	assertCode(t, w, 201)
	if w.Header().Get(idempotency.ReplayedHeader) != "" {
		t.Fatal("retry after 500 should run the handler, not replay")
	}
}

func TestWithCacheable(t *testing.T) {
	hn := newHarness(t, func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(400) },
		idempotency.WithCacheable(func(s int) bool { return s < 400 }))
	hn.do("POST", "k1", "x")
	hn.do("POST", "k1", "x")
	if hn.calls.Load() != 2 {
		t.Fatalf("400 should not be stored; handler ran %d times", hn.calls.Load())
	}
}

func TestPanicReleasesKey(t *testing.T) {
	var panicNext atomic.Bool
	panicNext.Store(true)
	hn := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		if panicNext.Swap(false) {
			panic("boom")
		}
		w.WriteHeader(201)
	})
	func() {
		defer func() {
			if recover() == nil {
				t.Fatal("panic was swallowed; it must propagate")
			}
		}()
		hn.do("POST", "k1", "x")
	}()
	assertCode(t, hn.do("POST", "k1", "x"), 201)
}

func TestKeyScopeSeparatesClients(t *testing.T) {
	st := memory.New()
	defer st.Close()
	var calls atomic.Int32
	h := idempotency.New(st, idempotency.WithKeyScope(func(r *http.Request) string {
		return r.Header.Get("X-User")
	})).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(201)
	}))
	for _, user := range []string{"alice", "bob"} {
		r := httptest.NewRequest("POST", "/", strings.NewReader("x"))
		r.Header.Set("Idempotency-Key", "same")
		r.Header.Set("X-User", user)
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	if calls.Load() != 2 {
		t.Fatalf("handler ran %d times, want 2 (one per user)", calls.Load())
	}
}

func TestOversizedResponseIsNotStored(t *testing.T) {
	hn := newHarness(t, func(w http.ResponseWriter, r *http.Request) {
		io.WriteString(w, "0123456789")
	}, idempotency.WithMaxResponseSize(5))
	w := hn.do("POST", "k1", "x")
	if w.Body.String() != "0123456789" {
		t.Fatalf("client got truncated body %q", w.Body.String())
	}
	hn.do("POST", "k1", "x")
	if hn.calls.Load() != 2 {
		t.Fatalf("oversized response should not be stored; handler ran %d times", hn.calls.Load())
	}
}

func TestImplicitOKIsStored(t *testing.T) {
	hn := newHarness(t, func(w http.ResponseWriter, r *http.Request) {})
	hn.do("POST", "k1", "x")
	w := hn.do("POST", "k1", "x")
	assertCode(t, w, 200)
	if w.Header().Get(idempotency.ReplayedHeader) != "true" {
		t.Fatal("empty 200 response should be replayed")
	}
}

func TestCustomHeaderAndMethods(t *testing.T) {
	hn := newHarness(t, created,
		idempotency.WithHeader("X-Request-Key"),
		idempotency.WithMethods("PUT"))
	r := func() {
		req := httptest.NewRequest("PUT", "/", strings.NewReader("x"))
		req.Header.Set("X-Request-Key", "k1")
		hn.h.ServeHTTP(httptest.NewRecorder(), req)
	}
	r()
	r()
	if hn.calls.Load() != 1 {
		t.Fatalf("handler ran %d times, want 1", hn.calls.Load())
	}
	hn.do("POST", "k2", "x")
	hn.do("POST", "k2", "x")
	if hn.calls.Load() != 3 {
		t.Fatal("POST should be unprotected when only PUT is configured")
	}
}

func TestCustomErrorWriter(t *testing.T) {
	hn := newHarness(t, created, idempotency.WithRequiredKey(true),
		idempotency.WithErrorWriter(func(w http.ResponseWriter, r *http.Request, status int, title, detail string) {
			w.WriteHeader(status)
			io.WriteString(w, "custom:"+title)
		}))
	w := hn.do("POST", "", "x")
	assertCode(t, w, 400)
	if !strings.HasPrefix(w.Body.String(), "custom:") {
		t.Fatalf("custom error writer not used: %q", w.Body.String())
	}
}

type failingStore struct{}

func (failingStore) Lock(context.Context, string, string, string, time.Duration) (*idempotency.Record, bool, error) {
	return nil, false, errors.New("down")
}
func (failingStore) Complete(context.Context, string, string, idempotency.Response, time.Duration) error {
	return nil
}
func (failingStore) Unlock(context.Context, string, string) error { return nil }

func TestStoreErrorIs503(t *testing.T) {
	var calls atomic.Int32
	h := idempotency.New(failingStore{}).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
	}))
	r := httptest.NewRequest("POST", "/", strings.NewReader("x"))
	r.Header.Set("Idempotency-Key", "k1")
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	assertCode(t, w, 503)
	if calls.Load() != 0 {
		t.Fatal("handler must not run when the store is unavailable")
	}
}

func TestNewPanicsOnNilStore(t *testing.T) {
	defer func() {
		if recover() == nil {
			t.Fatal("New(nil) should panic")
		}
	}()
	idempotency.New(nil)
}

func TestDefaultFingerprint(t *testing.T) {
	a := httptest.NewRequest("POST", "/a?x=1", nil)
	b := httptest.NewRequest("POST", "/a?x=2", nil)
	if idempotency.DefaultFingerprint(a, []byte("b")) == idempotency.DefaultFingerprint(b, []byte("b")) {
		t.Fatal("different query strings must produce different fingerprints")
	}
	first, second := idempotency.DefaultFingerprint(a, []byte("b")), idempotency.DefaultFingerprint(a, []byte("b"))
	if first != second {
		t.Fatal("fingerprint must be deterministic")
	}
}

// "a" + "b:c" and "a:b" + "c" must not land on the same store key.
func TestKeyScopeIsUnambiguous(t *testing.T) {
	st := memory.New()
	defer st.Close()
	var calls atomic.Int32
	h := idempotency.New(st, idempotency.WithKeyScope(func(r *http.Request) string {
		return r.Header.Get("X-User")
	})).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(201)
	}))
	for _, c := range []struct{ user, key string }{{"a", "b:c"}, {"a:b", "c"}} {
		r := httptest.NewRequest("POST", "/", strings.NewReader("x"))
		r.Header.Set("Idempotency-Key", c.key)
		r.Header.Set("X-User", c.user)
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	if calls.Load() != 2 {
		t.Fatalf("handler ran %d times, want 2: scopes collided", calls.Load())
	}
}

// brokenCompleteStore accepts locks but fails to save or release them.
type brokenCompleteStore struct{ idempotency.Store }

func (brokenCompleteStore) Complete(context.Context, string, string, idempotency.Response, time.Duration) error {
	return errors.New("disk on fire")
}
func (brokenCompleteStore) Unlock(context.Context, string, string) error {
	return errors.New("disk on fire")
}

func TestStoreErrorHandlerSeesCompleteAndUnlockFailures(t *testing.T) {
	var ops []string
	var status int
	mw := idempotency.New(brokenCompleteStore{memory.New()},
		idempotency.WithStoreErrorHandler(func(r *http.Request, op string, err error) {
			ops = append(ops, op)
		}))
	h := mw.Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(status)
	}))
	for _, status = range []int{201, 500} {
		r := httptest.NewRequest("POST", "/", strings.NewReader("x"))
		r.Header.Set("Idempotency-Key", "k"+strconv.Itoa(status))
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
	if len(ops) != 2 || ops[0] != "complete" || ops[1] != "unlock" {
		t.Fatalf("ops = %v, want [complete unlock]", ops)
	}
}

func TestStoreErrorHandlerIgnoresLostLock(t *testing.T) {
	st := memory.New()
	defer st.Close()
	reported := false
	h := idempotency.New(st,
		idempotency.WithLockTimeout(20*time.Millisecond),
		idempotency.WithStoreErrorHandler(func(*http.Request, string, error) { reported = true }),
	).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		// Outlive the lock, then let a retry take the key over.
		time.Sleep(60 * time.Millisecond)
		w.WriteHeader(201)
	}))

	done := make(chan struct{})
	go func() {
		defer close(done)
		r := httptest.NewRequest("POST", "/", strings.NewReader("x"))
		r.Header.Set("Idempotency-Key", "slow")
		h.ServeHTTP(httptest.NewRecorder(), r)
	}()
	time.Sleep(40 * time.Millisecond)
	// Takes over the expired lock, so the slow request's Complete is rejected.
	st.Lock(context.Background(), "slow", "other-fingerprint", "thief", time.Minute)
	<-done
	if reported {
		t.Fatal("ErrLockLost should not reach the store error handler")
	}
}

func BenchmarkReplay(b *testing.B) {
	st := memory.New()
	defer st.Close()
	h := idempotency.New(st).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(201)
		io.WriteString(w, `{"id":"pay_1"}`)
	}))
	body := strings.Repeat("x", 512)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		r := httptest.NewRequest("POST", "/payments", strings.NewReader(body))
		r.Header.Set("Idempotency-Key", "bench")
		h.ServeHTTP(httptest.NewRecorder(), r)
	}
}

func TestInformationalStatusIsNotFinal(t *testing.T) {
	var calls atomic.Int32
	st := memory.New()
	t.Cleanup(func() { st.Close() })
	h := idempotency.New(st).Handler(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.Header().Set("Link", "</style.css>; rel=preload; as=style")
		w.WriteHeader(http.StatusEarlyHints)
		w.WriteHeader(http.StatusCreated)
		io.WriteString(w, "created")
	}))
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)

	post := func() *http.Response {
		t.Helper()
		req, _ := http.NewRequest("POST", srv.URL+"/payments", strings.NewReader("x"))
		req.Header.Set("Idempotency-Key", "k1")
		resp, err := srv.Client().Do(req)
		if err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { resp.Body.Close() })
		return resp
	}

	for i, resp := range []*http.Response{post(), post()} {
		body, _ := io.ReadAll(resp.Body)
		if resp.StatusCode != http.StatusCreated || string(body) != "created" {
			t.Fatalf("request %d: got %d %q, want 201 %q", i+1, resp.StatusCode, body, "created")
		}
	}
	if calls.Load() != 1 {
		t.Fatalf("handler ran %d times, want 1", calls.Load())
	}
}
