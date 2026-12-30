package runs

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/strategy"
	"github.com/accruett/trading/internal/strategy/collection/macross"
)

const validBody = `{
	"strategy": "macross",
	"mode": "paper",
	"params": {"Timeframe": "5m", "Fast": 9, "Slow": 21, "Source": 3, "Direction": "long", "StopPercent": 2},
	"instrument_ids": [1],
	"amount_per_trade_paise": 10000000,
	"slippage_bps": 5,
	"max_trades_per_day": 10,
	"max_total_amount_paise": 50000000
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

	tests := []struct {
		name, old, new string // the edit that breaks validBody
		want           string // part of the error message
	}{
		{"not JSON", `{`, ``, "invalid request body"},
		{"live mode", `"paper"`, `"live"`, "mode must be paper"},
		{"no mode", `"mode"`, `"other"`, "mode must be paper"},
		{"no instruments", `[1]`, `[]`, "at least one instrument"},
		{"no amount", `"amount_per_trade_paise"`, `"other"`, "amount per trade"},
		{"negative slippage", `"slippage_bps": 5`, `"slippage_bps": -1`, "slippage"},
		{"slippage too large", `"slippage_bps": 5`, `"slippage_bps": 501`, "slippage"},
		{"no max trades", `"max_trades_per_day"`, `"other"`, "max trades per day"},
		{"no max total amount", `"max_total_amount_paise"`, `"other"`, "max total amount"},
		{"max total below one trade", `50000000`, `9999999`, "max total amount"},
		{"unknown strategy", `"macross"`, `"missing"`, "unknown strategy"},
		{"params the strategy rejects", `"Slow": 21`, `"Slow": 5`, "slow length"},
		{"unknown param", `"Fast"`, `"Extra": 1, "Fast"`, "unknown name"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			body := strings.NewReader(strings.Replace(validBody, tt.old, tt.new, 1))
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/strategy-runs", body))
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

	for _, id := range []string{"abc", "0", "-4"} {
		for method, path := range map[string]string{
			http.MethodGet:  "/api/v1/strategy-runs/" + id,
			http.MethodPost: "/api/v1/strategy-runs/" + id + "/stop",
		} {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), method, path, nil))
			if w.Code != http.StatusBadRequest {
				t.Errorf("%s %s: status = %d, want 400", method, path, w.Code)
			}
		}
	}
}
