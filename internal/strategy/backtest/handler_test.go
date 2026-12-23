package backtest

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/strategy"
	"github.com/accruett/trading/internal/strategy/collection/macross"
)

const validBody = `{
	"strategy": "macross",
	"params": {"Timeframe": "5m", "Fast": 9, "Slow": 21, "Source": 3, "Direction": "long", "StopPercent": 2},
	"instrument_ids": [1],
	"from_date": "2026-12-01",
	"to_date": "2026-12-12",
	"amount_per_trade_paise": 10000000,
	"slippage_bps": 5
}`

// newRegistry returns a registry holding only macross.
func newRegistry(t *testing.T) *strategy.Registry {
	t.Helper()
	r := strategy.NewRegistry()
	if err := r.Register("macross", macross.Definition); err != nil {
		t.Fatalf("Register() error = %v", err)
	}
	return r
}

// TestCreateBadInput: requests rejected before any query, so no database is
// needed.
func TestCreateBadInput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterRoutes(r.Group("/api/v1"), nil, newRegistry(t))

	today := time.Now().In(config.IST).Format(`"2006-01-02"`)
	tests := []struct {
		name, old, new string // the edit that breaks validBody
		want           string // part of the error message
	}{
		{"not JSON", `{`, ``, "invalid request body"},
		{"from_date with a time", `"2026-12-01"`, `"2026-12-01T00:00:00Z"`, "from_date"},
		{"no to_date", `"2026-12-12"`, `""`, "to_date"},
		{"to_date before from_date", `"2026-12-12"`, `"2026-11-30"`, "before from_date"},
		{"to_date today", `"2026-12-12"`, today, "before today"},
		{"no instruments", `[1]`, `[]`, "at least one instrument"},
		{"no amount", `"amount_per_trade_paise"`, `"other"`, "amount per trade"},
		{"negative amount", `10000000`, `-1`, "amount per trade"},
		{"negative slippage", `"slippage_bps": 5`, `"slippage_bps": -1`, "slippage"},
		{"slippage too large", `"slippage_bps": 5`, `"slippage_bps": 501`, "slippage"},
		{"unknown strategy", `"macross"`, `"missing"`, "unknown strategy"},
		{"params the strategy rejects", `"Slow": 21`, `"Slow": 5`, "slow length"},
		{"missing param", `"Source": 3,`, ``, "Source is missing"},
		{"null param", `"Source": 3`, `"Source": null`, "Source is missing"},
		{"param in the wrong case", `"Fast"`, `"fast"`, "Fast is missing"},
		{"unknown param", `"Fast"`, `"Extra": 1, "Fast"`, `unknown name`},
		{"no params", `"params"`, `"other"`, "macross params"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := strings.NewReader(strings.Replace(validBody, tt.old, tt.new, 1))
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/backtests", body))
			if w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), tt.want) {
				t.Errorf("got %d %s, want 400 with %q", w.Code, w.Body, tt.want)
			}
		})
	}
}

// TestBadID: an id that is not a positive integer is rejected before any
// query.
func TestBadID(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterRoutes(r.Group("/api/v1"), nil, newRegistry(t))

	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		for _, id := range []string{"abc", "0", "-4"} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, "/api/v1/backtests/"+id, nil))
			if w.Code != http.StatusBadRequest {
				t.Errorf("%s %s: status = %d, want 400", method, id, w.Code)
			}
		}
	}
	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/backtests/abc/run", nil))
	if w.Code != http.StatusBadRequest {
		t.Errorf("run abc: status = %d, want 400", w.Code)
	}
}

// TestAlreadyRunning: a running backtest is neither run again nor changed; both
// are refused before any query.
func TestAlreadyRunning(t *testing.T) {
	gin.SetMode(gin.TestMode)
	h := &handler{}
	h.running.Store(int64(3), true)
	r := gin.New()
	r.POST("/backtests/:id/run", h.run)
	r.PUT("/backtests/:id", h.update)

	for method, path := range map[string]string{
		http.MethodPost: "/backtests/3/run",
		http.MethodPut:  "/backtests/3",
	} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, nil))
		if w.Code != http.StatusConflict {
			t.Errorf("%s: status = %d, want 409 (body %s)", method, w.Code, w.Body)
		}
		if _, ok := h.running.Load(int64(3)); !ok {
			t.Errorf("%s: the refused request cleared the mark of the run still going", method)
		}
	}
}

func TestListStrategies(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterRoutes(r.Group("/api/v1"), nil, newRegistry(t))

	w := httptest.NewRecorder()
	r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/strategies", nil))
	var got struct {
		Strategies []strategyResponse `json:"strategies"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("got %d %s, want 200", w.Code, w.Body)
	}
	if len(got.Strategies) != 1 || got.Strategies[0].Name != "macross" {
		t.Fatalf("strategies = %+v, want only macross", got.Strategies)
	}
	// Values arrive as the params JSON needs them: "5m", not a number.
	if f := got.Strategies[0].Fields[0]; f.Name != "Timeframe" || f.Type != strategy.Select || f.Default != "5m" {
		t.Errorf("first field = %+v, want the Timeframe select with default 5m", f)
	}
}
