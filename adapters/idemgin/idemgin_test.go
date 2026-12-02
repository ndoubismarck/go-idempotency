package idemgin_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/adapters/idemgin"
	"github.com/ndoubismarck/go-idempotency/store/memory"
)

func setup(t *testing.T) (*gin.Engine, *int, *int) {
	gin.SetMode(gin.TestMode)
	st := memory.New()
	t.Cleanup(func() { st.Close() })

	handlerCalls, afterCalls := 0, 0
	r := gin.New()
	r.Use(idemgin.Middleware(idempotency.New(st)))
	r.POST("/payments", func(c *gin.Context) {
		handlerCalls++
		c.Header("X-Payment", "pay_123")
		c.JSON(http.StatusCreated, gin.H{"id": "pay_123"})
	}, func(c *gin.Context) { afterCalls++ })
	r.POST("/invalid", func(c *gin.Context) {
		handlerCalls++
		c.AbortWithStatusJSON(http.StatusBadRequest, gin.H{"error": "bad"})
	})
	r.POST("/status-only", func(c *gin.Context) {
		handlerCalls++
		c.Status(http.StatusAccepted)
	})
	return r, &handlerCalls, &afterCalls
}

func do(r http.Handler, path, key, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Idempotency-Key", key)
	w := httptest.NewRecorder()
	r.ServeHTTP(w, req)
	return w
}

func TestReplay(t *testing.T) {
	r, calls, after := setup(t)
	first := do(r, "/payments", "k1", "x")
	second := do(r, "/payments", "k1", "x")

	if first.Code != 201 || second.Code != 201 {
		t.Fatalf("codes = %d, %d; want 201, 201", first.Code, second.Code)
	}
	if *calls != 1 {
		t.Fatalf("handler ran %d times, want 1", *calls)
	}
	if *after != 1 {
		t.Fatalf("handlers after the replay must not run; ran %d times", *after)
	}
	if second.Body.String() != first.Body.String() || second.Header().Get("X-Payment") != "pay_123" {
		t.Fatalf("replay mismatch: %q vs %q", second.Body.String(), first.Body.String())
	}
	if second.Header().Get(idempotency.ReplayedHeader) != "true" {
		t.Fatal("missing replay header")
	}
}

func TestConflictAborts(t *testing.T) {
	r, calls, _ := setup(t)
	do(r, "/payments", "k1", "x")
	if w := do(r, "/payments", "k1", "y"); w.Code != 422 {
		t.Fatalf("code = %d, want 422", w.Code)
	}
	if *calls != 1 {
		t.Fatalf("handler ran %d times, want 1", *calls)
	}
}

func TestAbortedResponseIsStored(t *testing.T) {
	r, calls, _ := setup(t)
	do(r, "/invalid", "k1", "x")
	w := do(r, "/invalid", "k1", "x")
	if w.Code != 400 || w.Header().Get(idempotency.ReplayedHeader) != "true" || *calls != 1 {
		t.Fatalf("code=%d replayed=%q calls=%d", w.Code, w.Header().Get(idempotency.ReplayedHeader), *calls)
	}
}

func TestStatusWithoutBody(t *testing.T) {
	r, calls, _ := setup(t)
	if w := do(r, "/status-only", "k1", "x"); w.Code != 202 {
		t.Fatalf("first code = %d, want 202", w.Code)
	}
	w := do(r, "/status-only", "k1", "x")
	if w.Code != 202 || *calls != 1 {
		t.Fatalf("replay code=%d calls=%d, want 202 and 1", w.Code, *calls)
	}
}
