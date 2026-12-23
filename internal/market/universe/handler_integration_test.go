//go:build integration

package universe

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

// testBroker keeps the test's mappings apart from real ones and from those of
// other packages' tests, which run at the same time.
const testBroker = "universe-test"

// TestUniverse runs the endpoints against Postgres: only listed cash and
// index instruments can be added, adding twice is fine, search finds by
// symbol and name and marks members, the start of the history is from 1 January
// 2021 to yesterday, and remove takes one out.
func TestUniverse(t *testing.T) {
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
	// Test rows use exchange tokens no real contract has.
	cleanup := func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM universe_instruments WHERE instrument_id IN
			(SELECT id FROM instruments WHERE exchange_token BETWEEN 900000101 AND 900000104)`)
		_, _ = pool.Exec(bg, `DELETE FROM candles WHERE instrument_id IN
			(SELECT id FROM instruments WHERE exchange_token BETWEEN 900000101 AND 900000104)`)
		_, _ = pool.Exec(bg, `DELETE FROM broker_instruments WHERE broker = $1`, testBroker)
		_, _ = pool.Exec(bg, `DELETE FROM instruments WHERE exchange_token BETWEEN 900000101 AND 900000104`)
	}
	cleanup()
	t.Cleanup(cleanup)

	eq := insert(t, pool, 900000101, "ZZUNIA", "ZZ UNIVERSE ALPHA", nil, true)
	fut := insert(t, pool, 900000102, "ZZUNIA26DECFUT", "ZZUNIA", ptr("2026-12-31"), true)
	unlisted := insert(t, pool, 900000103, "ZZUNIB", "ZZ UNIVERSE BETA", nil, false)
	idx := insert(t, pool, 900000104, "ZZ UNI INDEX", "ZZ UNI INDEX", nil, true)

	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterRoutes(r.Group("/api/v1"), db.New(pool), testBroker)
	do := func(method, path string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequestWithContext(ctx, method, path, nil))
		return w
	}
	put := func(id int64) int {
		return do(http.MethodPut, "/api/v1/market/universe/"+strconv.FormatInt(id, 10)).Code
	}

	for name, tt := range map[string]struct {
		id   int64
		want int
	}{
		"equity":             {eq, http.StatusNoContent},
		"equity again":       {eq, http.StatusNoContent},
		"index":              {idx, http.StatusNoContent},
		"future":             {fut, http.StatusNotFound},
		"not listed":         {unlisted, http.StatusNotFound},
		"no such instrument": {999_999_999_999, http.StatusNotFound},
	} {
		if got := put(tt.id); got != tt.want {
			t.Errorf("add %s: status %d, want %d", name, got, tt.want)
		}
	}

	ids, err := db.New(pool).UniverseIDs(ctx)
	if err != nil {
		t.Fatalf("UniverseIDs: %v", err)
	}
	if !slices.Contains(ids, eq) || !slices.Contains(ids, idx) || slices.Contains(ids, fut) || slices.Contains(ids, unlisted) {
		t.Errorf("UniverseIDs = %v, want %d and %d, not %d or %d", ids, eq, idx, fut, unlisted)
	}

	// Search by symbol prefix (lower case) and by name; the future and the
	// unlisted one never show.
	var res struct {
		Instruments []searchResponse `json:"instruments"`
	}
	w := do(http.MethodGet, "/api/v1/market/instruments/search?q=zzuni")
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || w.Code != http.StatusOK {
		t.Fatalf("search: %d %s", w.Code, w.Body)
	}
	if len(res.Instruments) != 1 || res.Instruments[0].InstrumentID != eq || !res.Instruments[0].InUniverse {
		t.Errorf("search zzuni = %+v, want only ZZUNIA, in the universe", res.Instruments)
	}
	w = do(http.MethodGet, "/api/v1/market/instruments/search?q=universe+alpha")
	if err := json.Unmarshal(w.Body.Bytes(), &res); err != nil || len(res.Instruments) != 1 || res.Instruments[0].InstrumentID != eq {
		t.Errorf("search by name = %d %s, want only ZZUNIA", w.Code, w.Body)
	}

	// The day the history starts: the index keeps the one accepted.
	setFrom := func(id int64, from string) int {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodPut,
			"/api/v1/market/universe/"+strconv.FormatInt(id, 10)+"/history", strings.NewReader(`{"from": "`+from+`"}`)))
		return w.Code
	}
	today := time.Now().In(config.IST)
	for _, tt := range []struct {
		name string
		id   int64
		from string
		want int
	}{
		{"yesterday", idx, today.AddDate(0, 0, -1).Format(time.DateOnly), http.StatusNoContent},
		{"the first day", idx, "2021-01-01", http.StatusNoContent},
		{"before the first day", idx, "2020-12-31", http.StatusBadRequest},
		{"today", idx, today.Format(time.DateOnly), http.StatusBadRequest},
		{"not a date", idx, "1 Jan 2021", http.StatusBadRequest},
		{"outside the universe", unlisted, "2021-01-01", http.StatusNotFound},
	} {
		if got := setFrom(tt.id, tt.from); got != tt.want {
			t.Errorf("history from %s: status %d, want %d", tt.name, got, tt.want)
		}
	}

	// Remove, then removing again is 404.
	path := "/api/v1/market/universe/" + strconv.FormatInt(eq, 10)
	if got := do(http.MethodDelete, path).Code; got != http.StatusNoContent {
		t.Errorf("remove: status %d, want 204", got)
	}
	if got := do(http.MethodDelete, path).Code; got != http.StatusNotFound {
		t.Errorf("remove again: status %d, want 404", got)
	}

	if ids, err := db.New(pool).UniverseIDs(ctx); err != nil || slices.Contains(ids, eq) {
		t.Errorf("UniverseIDs after the removal = %v, %v, want without %d", ids, err, eq)
	}

	// The equity is back, without candles. The index has some; its older 1d one
	// does not count.
	if got := put(eq); got != http.StatusNoContent {
		t.Fatalf("add after the removal: status %d, want 204", got)
	}
	firstCandle := time.Date(2022, 12, 5, 9, 15, 0, 0, config.IST)
	for tf, start := range map[string]time.Time{"1m": firstCandle, "1d": firstCandle.AddDate(-1, 0, 0)} {
		if _, err := pool.Exec(ctx, `INSERT INTO candles VALUES ($1, $2, $3, 1, 1, 1, 1, 1), ($1, $2, $4, 1, 1, 1, 1, 1)`,
			idx, tf, start, start.AddDate(0, 0, 1)); err != nil {
			t.Fatalf("insert %s candles: %v", tf, err)
		}
	}

	// The broker stops listing the index: it stays in the list, marked.
	if _, err := pool.Exec(ctx, `DELETE FROM broker_instruments WHERE broker = $1 AND instrument_id = $2`, testBroker, idx); err != nil {
		t.Fatalf("unmap index: %v", err)
	}
	var list struct {
		Instruments []instrumentResponse `json:"instruments"`
	}
	w = do(http.MethodGet, "/api/v1/market/universe")
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	byID := map[int64]instrumentResponse{}
	for _, in := range list.Instruments {
		byID[in.InstrumentID] = in
	}
	if in, ok := byID[eq]; !ok || in.FirstCandleAt != nil {
		t.Errorf("list entry of %d = %+v (present %v), want present and without a first candle", eq, in, ok)
	}
	if in := byID[idx]; in.FirstCandleAt == nil || !in.FirstCandleAt.Equal(firstCandle) {
		t.Errorf("first_candle_at = %v, want %v", in.FirstCandleAt, firstCandle)
	}
	if in, ok := byID[idx]; !ok || in.Listed {
		t.Errorf("list entry of %d = %+v (present %v), want present and not listed", idx, in, ok)
	} else if in.HistoryFrom == nil || *in.HistoryFrom != "2021-01-01" {
		t.Errorf("history_from = %v, want 2021-01-01", in.HistoryFrom)
	}
}

// insert adds an instruments row, mapped for testBroker when listed, and
// returns its id.
func insert(t *testing.T, pool *pgxpool.Pool, token int64, symbol, name string, expiry *string, listed bool) int64 {
	t.Helper()
	ctx := context.Background()
	segment, typ := "NSE_EQ", "EQ"
	if expiry != nil {
		segment, typ = "NSE_FO", "FUT"
	}
	var id int64
	err := pool.QueryRow(ctx, `INSERT INTO instruments
		(segment, exchange_token, expiry, tradingsymbol, name, instrument_type, tick_size_paise, lot_size)
		VALUES ($1, $2, $3::date, $4, $5, $6, 5, 1) RETURNING id`,
		segment, token, expiry, symbol, name, typ).Scan(&id)
	if err != nil {
		t.Fatalf("insert %s: %v", symbol, err)
	}
	if listed {
		if _, err := pool.Exec(ctx, `INSERT INTO broker_instruments (broker, broker_token, instrument_id, broker_symbol)
			VALUES ($1, $2, $3, $4)`, testBroker, strconv.FormatInt(token, 10), id, symbol); err != nil {
			t.Fatalf("map %s: %v", symbol, err)
		}
	}
	return id
}

func ptr(s string) *string { return &s }
