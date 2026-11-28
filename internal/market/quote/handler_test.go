package quote_test

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/market/quote"
	"github.com/accruett/trading/internal/market/ticker"
)

func TestListQuotes(t *testing.T) {
	c := quote.NewCache()
	at := time.Date(2026, 11, 5, 3, 45, 0, 0, time.UTC)
	c.Set(ticker.Tick{InstrumentID: 408065, LTPPaise: 187450, Volume: 50600, At: at})
	c.Set(ticker.Tick{InstrumentID: 256265, LTPPaise: 2410005, At: at}) // index: volume 0

	code, body := get(t, c)
	if code != http.StatusOK {
		t.Fatalf("status = %d, want 200; body %s", code, body)
	}
	want := `{"quotes":[` +
		`{"instrument_id":256265,"ltp_paise":2410005,"volume":0,"oi":0,"at":"2026-11-05T03:45:00Z"},` +
		`{"instrument_id":408065,"ltp_paise":187450,"volume":50600,"oi":0,"at":"2026-11-05T03:45:00Z"}]}`
	if body != want {
		t.Errorf("body =\n%s\nwant\n%s", body, want)
	}
}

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
	quote.RegisterRoutes(r.Group("/api/v1"), c)

	w := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/market/quotes", nil)
	r.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}
