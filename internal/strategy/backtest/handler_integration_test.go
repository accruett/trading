//go:build integration

package backtest

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

// TestBacktests runs the endpoints against Postgres: only universe
// instruments that are not an index can be used, a saved backtest comes back as it was sent from
// create, get and list, and a deleted one is gone.
func TestBacktests(t *testing.T) {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)

	// The test instrument uses an exchange token no real contract has.
	const token = 900000301
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM backtests WHERE instrument_ids &&
			ARRAY(SELECT id FROM instruments WHERE exchange_token = $1)`, token)
		_, _ = pool.Exec(ctx, `DELETE FROM universe_instruments WHERE instrument_id IN
			(SELECT id FROM instruments WHERE exchange_token = $1)`, token)
		_, _ = pool.Exec(ctx, `DELETE FROM instruments WHERE exchange_token = $1`, token)
	}
	cleanup()
	t.Cleanup(cleanup)
	var instrumentID int64
	if err := pool.QueryRow(ctx, `INSERT INTO instruments
		(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
		VALUES ('NSE_EQ', $1, 'ZZBACKTEST', 'EQ', 5, 1) RETURNING id`, token).Scan(&instrumentID); err != nil {
		t.Fatalf("insert instrument: %v", err)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterRoutes(r.Group("/api/v1"), pool, newRegistry(t))
	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
		return w
	}
	// The instrument twice: it must be saved once.
	body := strings.Replace(validBody, `[1]`, fmt.Sprintf("[%d, %d]", instrumentID, instrumentID), 1)

	if w := do(http.MethodPost, "/api/v1/backtests", body); w.Code != http.StatusBadRequest {
		t.Fatalf("create outside the universe: %d %s, want 400", w.Code, w.Body)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO universe_instruments (instrument_id) VALUES ($1)`, instrumentID); err != nil {
		t.Fatalf("add to universe: %v", err)
	}

	// The same instrument as an index: in the universe, but nothing to buy.
	setType := func(typ string) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE instruments SET instrument_type = $2 WHERE id = $1`, instrumentID, typ); err != nil {
			t.Fatalf("set the instrument type: %v", err)
		}
	}
	setType("INDEX")
	if w := do(http.MethodPost, "/api/v1/backtests", body); w.Code != http.StatusBadRequest || !strings.Contains(w.Body.String(), "not an index") {
		t.Fatalf("create with an index: %d %s, want 400", w.Code, w.Body)
	}
	setType("EQ")

	check := func(name string, got backtestResponse) {
		t.Helper()
		var params struct{ Fast, Slow int }
		if err := json.Unmarshal(got.Params, &params); err != nil || params.Fast != 9 || params.Slow != 21 {
			t.Errorf("%s: params = %s, want those sent", name, got.Params)
		}
		if got.Strategy != "macross" || !slices.Equal(got.InstrumentIDs, []int64{instrumentID}) ||
			got.FromDate != "2026-12-01" || got.ToDate != "2026-12-12" || got.AmountPerTradePaise != 10000000 || got.SlippageBps != 5 || got.CreatedAt.IsZero() {
			t.Errorf("%s = %+v, want what was sent", name, got)
		}
	}

	var created backtestResponse
	w := do(http.MethodPost, "/api/v1/backtests", body)
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s, want 201", w.Code, w.Body)
	}
	check("create", created)

	path := "/api/v1/backtests/" + strconv.FormatInt(created.ID, 10)
	var got backtestResponse
	w = do(http.MethodGet, path, "")
	if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
		t.Fatalf("get: %d %s, want 200", w.Code, w.Body)
	}
	check("get", got)

	var list struct {
		Backtests []backtestResponse `json:"backtests"`
	}
	w = do(http.MethodGet, "/api/v1/backtests", "")
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != http.StatusOK {
		t.Fatalf("list: %d %s, want 200", w.Code, w.Body)
	}
	i := slices.IndexFunc(list.Backtests, func(b backtestResponse) bool { return b.ID == created.ID })
	if i < 0 {
		t.Fatalf("list does not have backtest %d", created.ID)
	}
	check("list", list.Backtests[i])

	// Changing the settings deletes the trades of the old ones.
	if _, err := pool.Exec(ctx, `INSERT INTO backtest_trades
		(backtest_id, instrument_id, side, entered_at, entry_price_paise, entry_reason, quantity)
		VALUES ($1, $2, 'long', now(), 10000, 'test', 1)`, created.ID, instrumentID); err != nil {
		t.Fatalf("insert trade: %v", err)
	}
	trades := func() (n int) {
		t.Helper()
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM backtest_trades WHERE backtest_id = $1`, created.ID).Scan(&n); err != nil {
			t.Fatalf("count trades: %v", err)
		}
		return n
	}
	if w := do(http.MethodPut, path, strings.Replace(body, `"2026-12-12"`, `"2026-11-01"`, 1)); w.Code != http.StatusBadRequest || trades() != 1 {
		t.Errorf("update with bad days: %d %s, want 400 and the trade kept", w.Code, w.Body)
	}
	var updated backtestResponse
	w = do(http.MethodPut, path, strings.Replace(body, `"2026-12-12"`, `"2026-12-11"`, 1))
	if err := json.Unmarshal(w.Body.Bytes(), &updated); err != nil || w.Code != http.StatusOK {
		t.Fatalf("update: %d %s, want 200", w.Code, w.Body)
	}
	if updated.ID != created.ID || updated.ToDate != "2026-12-11" || !updated.CreatedAt.Equal(created.CreatedAt) {
		t.Errorf("update = %+v, want the same backtest with the new last day", updated)
	}
	if n := trades(); n != 0 {
		t.Errorf("%d trades after an update, want 0", n)
	}

	// A row saved before the strategy gained a param: the page is told why.
	var oldID int64
	if err := pool.QueryRow(ctx, `INSERT INTO backtests (strategy, params, instrument_ids, from_date, to_date, amount_per_trade_paise, slippage_bps)
		VALUES ('macross', '{"Timeframe": "5m", "Fast": 9, "Slow": 21, "Direction": "long", "StopPercent": 2}', $1, '2026-12-01', '2026-12-01', 10000000, 0)
		RETURNING id`, []int64{instrumentID}).Scan(&oldID); err != nil {
		t.Fatalf("insert old backtest: %v", err)
	}
	w = do(http.MethodPost, fmt.Sprintf("/api/v1/backtests/%d/run", oldID), "")
	if w.Code != http.StatusUnprocessableEntity || !strings.Contains(w.Body.String(), "Source is missing") {
		t.Errorf("run without a param: %d %s, want 422 with the missing name", w.Code, w.Body)
	}

	if w := do(http.MethodDelete, path, ""); w.Code != http.StatusNoContent {
		t.Errorf("delete: status %d, want 204", w.Code)
	}
	for _, method := range []string{http.MethodGet, http.MethodDelete} {
		if w := do(method, path, ""); w.Code != http.StatusNotFound {
			t.Errorf("%s after delete: status %d, want 404", method, w.Code)
		}
	}
	if w := do(http.MethodPut, path, body); w.Code != http.StatusNotFound {
		t.Errorf("update after delete: status %d, want 404", w.Code)
	}
	if w := do(http.MethodPost, path+"/run", ""); w.Code != http.StatusNotFound {
		t.Errorf("run after delete: status %d, want 404", w.Code)
	}
}
