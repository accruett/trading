package candle

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/config"
)

// get calls GET /api/v1/market/candles?query on a router with only this
// feature's routes (no auth: RequireUser is tested in user/auth).
func get(t *testing.T, h *handler, query string) (int, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/v1/market/candles", h.list)

	w := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/market/candles?"+query, nil)
	r.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func TestListRejectsBadParams(t *testing.T) {
	for query, want := range map[string]string{
		"timeframe=1m":                              `{"error":"instrument_id must be a positive number"}`,
		"instrument_id=0&timeframe=1m":              `{"error":"instrument_id must be a positive number"}`,
		"instrument_id=abc&timeframe=1m":            `{"error":"instrument_id must be a positive number"}`,
		"instrument_id=1":                           `{"error":"timeframe must be 1m, 5m, 15m, 1h or 1d"}`,
		"instrument_id=1&timeframe=1w":              `{"error":"timeframe must be 1m, 5m, 15m, 1h or 1d"}`,
		"instrument_id=1&timeframe=1m&limit=0":      `{"error":"limit must be a number from 1 to 1000"}`,
		"instrument_id=1&timeframe=1m&limit=1001":   `{"error":"limit must be a number from 1 to 1000"}`,
		"instrument_id=1&timeframe=1m&before=10:15": `{"error":"before must be an RFC 3339 time, e.g. 2026-11-28T10:15:00+05:30"}`,
	} {
		// No queries: bad params must be refused before the database is used.
		code, body := get(t, &handler{}, query)
		if code != http.StatusBadRequest || body != want {
			t.Errorf("%s: %d %s, want 400 %s", query, code, body, want)
		}
	}
}

func TestParseParams(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		"/?instrument_id=42&timeframe=15m&before=2026-11-25T10:15:00%2B05:30&limit=50", nil)

	p, tf, msg := parseParams(c)
	if msg != "" {
		t.Fatalf("parseParams: %s", msg)
	}
	if p.InstrumentID != 42 || p.Timeframe != "15m" || tf != TF15m || p.RowLimit != 50 ||
		p.Before == nil || p.Before.UTC().Format("15:04") != "04:45" {
		t.Errorf("params = %+v, tf %s", p, tf)
	}

	c, _ = gin.CreateTestContext(httptest.NewRecorder()) // a new one: gin caches the query
	c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/?instrument_id=7&timeframe=1d&before=", nil)
	p, _, msg = parseParams(c)
	if msg != "" || p.Before != nil || p.RowLimit != defaultLimit {
		t.Errorf("defaults = %+v, %q; want no before and limit %d", p, msg, defaultLimit)
	}
}

// 2026-11-25 is a Wednesday with a normal 09:15-15:30 session; 2026-11-28 a Saturday.
func TestForming(t *testing.T) {
	at := func(day, h, m int) time.Time { return time.Date(2026, 11, day, h, m, 0, 0, config.IST) }
	for name, tc := range map[string]struct {
		start time.Time
		tf    TimeFrame
		now   time.Time
		want  bool
	}{
		"1m in its minute":           {at(25, 10, 15), TF1m, at(25, 10, 15).Add(30 * time.Second), true},
		"1m after its minute":        {at(25, 10, 15), TF1m, at(25, 10, 16), false},
		"last 1h, ends at the close": {at(25, 15, 15), TF1h, at(25, 15, 29), true},
		"last 1h after the close":    {at(25, 15, 15), TF1h, at(25, 15, 30), false},
		"1d during the session":      {at(25, 0, 0), TF1d, at(25, 12, 0), true},
		"1d after the close":         {at(25, 0, 0), TF1d, at(25, 16, 0), false},
		"yesterday's 1d":             {at(23, 0, 0), TF1d, at(25, 12, 0), false},
		"no session today":           {at(27, 0, 0), TF1d, at(28, 12, 0), false},
	} {
		if got := Forming(tc.start, tc.tf, tc.now); got != tc.want {
			t.Errorf("%s: forming = %v, want %v", name, got, tc.want)
		}
	}
}
