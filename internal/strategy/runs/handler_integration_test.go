//go:build integration

package runs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

// TestStrategyRuns runs the endpoints against Postgres: only universe
// instruments can be used, a created run comes back active from create, get
// and list, and stopping it works once.
func TestStrategyRuns(t *testing.T) {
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
	const token = 900000401
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM strategy_runs WHERE instrument_ids &&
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
		VALUES ('NSE_EQ', $1, 'ZZSTRATEGYRUN', 'EQ', 5, 1) RETURNING id`, token).Scan(&instrumentID); err != nil {
		t.Fatalf("insert instrument: %v", err)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	queries := db.New(pool)
	RegisterRoutes(r.Group("/api/v1"), queries, newRegistry(t))
	do := func(method, path, body string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequestWithContext(ctx, method, path, strings.NewReader(body)))
		return w
	}
	const base = "/api/v1/strategy-runs"
	// The instrument twice: it must be saved once.
	body := strings.Replace(validBody, `[1]`, fmt.Sprintf("[%d, %d]", instrumentID, instrumentID), 1)

	if w := do(http.MethodPost, base, body); w.Code != http.StatusBadRequest {
		t.Fatalf("create outside the universe: %d %s, want 400", w.Code, w.Body)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO universe_instruments (instrument_id) VALUES ($1)`, instrumentID); err != nil {
		t.Fatalf("add to universe: %v", err)
	}

	check := func(name string, got runResponse) {
		t.Helper()
		var params struct{ Fast, Slow int }
		if err := json.Unmarshal(got.Params, &params); err != nil || params.Fast != 9 || params.Slow != 21 {
			t.Errorf("%s: params = %s, want those sent", name, got.Params)
		}
		if got.Strategy != "macross" || got.Mode != "paper" || !slices.Equal(got.InstrumentIDs, []int64{instrumentID}) ||
			got.AmountPerTradePaise != 10000000 || got.SlippageBps == nil || *got.SlippageBps != 5 ||
			got.MaxTradesPerDay != 10 || got.MaxTotalAmountPaise != 50000000 || got.CreatedAt.IsZero() {
			t.Errorf("%s = %+v, want what was sent", name, got)
		}
	}
	var created runResponse
	w := do(http.MethodPost, base, body)
	if err := json.Unmarshal(w.Body.Bytes(), &created); err != nil || w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s, want 201", w.Code, w.Body)
	}
	check("create", created)

	path := fmt.Sprintf("%s/%d", base, created.ID)
	get := func() (got runResponse) {
		t.Helper()
		w := do(http.MethodGet, path, "")
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK {
			t.Fatalf("get: %d %s, want 200", w.Code, w.Body)
		}
		return got
	}
	check("get", get())

	var list struct {
		StrategyRuns []runResponse `json:"strategy_runs"`
	}
	w = do(http.MethodGet, base, "")
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != http.StatusOK {
		t.Fatalf("list: %d %s, want 200", w.Code, w.Body)
	}
	i := slices.IndexFunc(list.StrategyRuns, func(r runResponse) bool { return r.ID == created.ID })
	if i < 0 {
		t.Fatalf("list does not have run %d", created.ID)
	}
	check("list", list.StrategyRuns[i])

	active := func() bool {
		t.Helper()
		rows, err := queries.ListActiveStrategyRuns(ctx)
		if err != nil {
			t.Fatalf("list active: %v", err)
		}
		return slices.ContainsFunc(rows, func(r db.StrategyRun) bool { return r.ID == created.ID })
	}
	if created.StoppedAt != nil || !active() {
		t.Error("a new run is not active")
	}
	if w := do(http.MethodPost, path+"/stop", ""); w.Code != http.StatusNoContent {
		t.Fatalf("stop: %d %s, want 204", w.Code, w.Body)
	}
	stopped := get().StoppedAt
	if stopped == nil || active() {
		t.Fatal("the run is still active after stop")
	}
	// A second stop is refused and keeps the first time.
	if w := do(http.MethodPost, path+"/stop", ""); w.Code != http.StatusNotFound {
		t.Errorf("second stop: %d %s, want 404", w.Code, w.Body)
	}
	if again := get().StoppedAt; again == nil || !again.Equal(*stopped) {
		t.Errorf("stopped_at after a second stop = %v, want %v", again, stopped)
	}
	if w := do(http.MethodGet, base+"/999999999999", ""); w.Code != http.StatusNotFound {
		t.Errorf("get a missing run: %d %s, want 404", w.Code, w.Body)
	}
}
