package quote_test

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/market/quote"
)

func TestListQuotesEmpty(t *testing.T) {
	code, body := get(t, quote.NewCache())
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200", code)
	}
	if want := `{"quotes":[]}`; body != want {
		t.Errorf("body = %s, want %s", body, want)
	}
}

// get calls GET /api/v1/market/quotes on a router with only this feature's
// routes (no auth: RequireUser is tested in user/auth).
func get(t *testing.T, c *quote.Cache) (int, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	quote.RegisterRoutes(r.Group("/api/v1"), c, nil)

	w := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/market/quotes", nil)
	r.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}
