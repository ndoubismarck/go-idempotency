package idemecho_test

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/labstack/echo/v4"

	"github.com/ndoubismarck/go-idempotency"
	"github.com/ndoubismarck/go-idempotency/adapters/idemecho"
	"github.com/ndoubismarck/go-idempotency/store/memory"
)

func setup(t *testing.T) (*echo.Echo, *int) {
	st := memory.New()
	t.Cleanup(func() { st.Close() })

	calls := 0
	e := echo.New()
	e.Use(idemecho.Middleware(idempotency.New(st)))
	e.POST("/payments", func(c echo.Context) error {
		calls++
		c.Response().Header().Set("X-Payment", "pay_123")
		return c.JSON(http.StatusCreated, map[string]string{"id": "pay_123"})
	})
	e.POST("/invalid", func(c echo.Context) error {
		calls++
		return echo.NewHTTPError(http.StatusBadRequest, "amount is required")
	})
	e.POST("/broken", func(c echo.Context) error {
		calls++
		return echo.NewHTTPError(http.StatusInternalServerError, "database down")
	})
	return e, &calls
}

func do(e *echo.Echo, path, key, body string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", path, strings.NewReader(body))
	req.Header.Set("Idempotency-Key", key)
	w := httptest.NewRecorder()
	e.ServeHTTP(w, req)
	return w
}

func TestReplay(t *testing.T) {
	e, calls := setup(t)
	first := do(e, "/payments", "k1", "x")
	second := do(e, "/payments", "k1", "x")
	if first.Code != 201 || second.Code != 201 || *calls != 1 {
		t.Fatalf("codes=%d,%d calls=%d", first.Code, second.Code, *calls)
	}
	if second.Body.String() != first.Body.String() || second.Header().Get("X-Payment") != "pay_123" {
		t.Fatalf("replay mismatch: %q vs %q", second.Body.String(), first.Body.String())
	}
	if second.Header().Get(idempotency.ReplayedHeader) != "true" {
		t.Fatal("missing replay header")
	}
}

// The key case: an error returned by the handler must be stored as the real
// error response, not as an empty 200.
func TestReturnedErrorIsStoredAndReplayed(t *testing.T) {
	e, calls := setup(t)
	first := do(e, "/invalid", "k1", "x")
	second := do(e, "/invalid", "k1", "x")
	if first.Code != 400 || second.Code != 400 {
		t.Fatalf("codes = %d, %d; want 400, 400", first.Code, second.Code)
	}
	if !strings.Contains(second.Body.String(), "amount is required") {
		t.Fatalf("replayed body = %q", second.Body.String())
	}
	if *calls != 1 {
		t.Fatalf("handler ran %d times, want 1", *calls)
	}
}

func TestServerErrorIsRetried(t *testing.T) {
	e, calls := setup(t)
	do(e, "/broken", "k1", "x")
	do(e, "/broken", "k1", "x")
	if *calls != 2 {
		t.Fatalf("5xx must not be stored; handler ran %d times", *calls)
	}
}

func TestConflict(t *testing.T) {
	e, _ := setup(t)
	do(e, "/payments", "k1", "x")
	if w := do(e, "/payments", "k1", "y"); w.Code != 422 {
		t.Fatalf("code = %d, want 422", w.Code)
	}
}
