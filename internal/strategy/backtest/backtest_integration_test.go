//go:build integration

package backtest

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// TestWarmUpCache: each instrument gets its own newest candles from before
// the first day, oldest first, in each timeframe asked for. The first day's
// 1d candle starts at 00:00 IST and must not get in.
func TestWarmUpCache(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)

	// The test instruments use exchange tokens no real contract has.
	tokens := []int64{900000302, 900000303}
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM candles WHERE instrument_id IN
			(SELECT id FROM instruments WHERE exchange_token = ANY($1))`, tokens)
		_, _ = pool.Exec(context.Background(), `DELETE FROM instruments WHERE exchange_token = ANY($1)`, tokens)
	}
	cleanup()
	t.Cleanup(cleanup)
	ids := make([]int64, len(tokens))
	for i, token := range tokens {
		if err := pool.QueryRow(ctx, `INSERT INTO instruments
			(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
			VALUES ('NSE_EQ', $1, 'ZZWARMUP', 'EQ', 5, 1) RETURNING id`, token).Scan(&ids[i]); err != nil {
			t.Fatalf("insert instrument: %v", err)
		}
	}

	at := func(month time.Month, day, hour, minute int) time.Time {
		return time.Date(2026, month, day, hour, minute, 0, 0, config.IST)
	}
	insert := func(id int64, tf candle.TimeFrame, closePaise int64, start time.Time) {
		t.Helper()
		if _, err := pool.Exec(ctx, `INSERT INTO candles
			(instrument_id, timeframe, start_at, open_paise, high_paise, low_paise, close_paise, volume)
			VALUES ($1, $2, $3, 1, 4, 0, $4, 5)`, id, tf.String(), start, closePaise); err != nil {
			t.Fatalf("insert candle: %v", err)
		}
	}
	// The close tells the candles apart. The first day is 1 December.
	for _, id := range ids {
		insert(id, candle.TF15m, id*100+1, at(time.November, 30, 14, 45))
		insert(id, candle.TF15m, id*100+2, at(time.November, 30, 15, 0))
		insert(id, candle.TF15m, id*100+3, at(time.November, 30, 15, 15))
		insert(id, candle.TF15m, id*100+4, at(time.December, 1, 9, 15))
		insert(id, candle.TF1d, id*100+5, at(time.November, 30, 0, 0))
		insert(id, candle.TF1d, id*100+6, at(time.December, 1, 0, 0))
	}
	insert(ids[0], candle.TF5m, 1, at(time.November, 30, 15, 0)) // not asked for

	cache := candle.NewCache()
	b := db.Backtest{InstrumentIds: ids, FromDate: time.Date(2026, 12, 1, 0, 0, 0, 0, time.UTC)} // as a date column reads
	if err := warmUpCache(ctx, db.New(pool), cache, map[candle.TimeFrame]int{candle.TF15m: 2, candle.TF1d: 3}, b); err != nil {
		t.Fatalf("warmUpCache: %v", err)
	}

	closes := func(tf candle.TimeFrame, id int64) (out []int64) {
		for _, c := range cache.Last(tf, id, 10) {
			out = append(out, c.ClosePaise)
		}
		return out
	}
	for _, id := range ids {
		if got, want := closes(candle.TF15m, id), []int64{id*100 + 2, id*100 + 3}; !slices.Equal(got, want) {
			t.Errorf("instrument %d 15m closes = %v, want %v", id, got, want)
		}
		if got, want := closes(candle.TF1d, id), []int64{id*100 + 5}; !slices.Equal(got, want) {
			t.Errorf("instrument %d 1d closes = %v, want %v", id, got, want)
		}
	}
	if got := closes(candle.TF5m, ids[0]); got != nil {
		t.Errorf("5m closes = %v, want none", got)
	}

	last := cache.Last(candle.TF15m, ids[0], 1)
	want := candle.Candle{InstrumentID: ids[0], OpenPaise: 1, HighPaise: 4, LowPaise: 0, ClosePaise: ids[0]*100 + 3, Volume: 5}
	if len(last) != 1 || !last[0].StartAt.Equal(at(time.November, 30, 15, 15)) {
		t.Fatalf("newest 15m candle = %+v, want the one at 15:15", last)
	}
	want.StartAt = last[0].StartAt // compared above
	if last[0] != want {
		t.Errorf("newest 15m candle = %+v, want %+v", last[0], want)
	}
}

// spyStrategy records the 15m and 1d candles it can see at each call of In.
type spyStrategy struct {
	cache *candle.Cache
	ids   []int64
	seen  map[time.Time]map[int64][]candle.Candle // 15m, by now in UTC, then instrument
	days  map[time.Time]map[int64][]candle.Candle // 1d, the same way
	side  strategy.Side                           // of every signal
	enter map[time.Time][]int64                   // instruments to enter, by now in UTC
	stop  map[time.Time]int64                     // stop of the entries at now in UTC; none if missing
	exit  map[time.Time][]int64                   // instruments to exit, the same way
	asked map[time.Time][]int64                   // instruments Out was asked about, by now in UTC, sorted
}

func (s *spyStrategy) GetBackdatedCandleCount() map[candle.TimeFrame]int {
	return map[candle.TimeFrame]int{candle.TF15m: 1, candle.TF1d: 1}
}

func (s *spyStrategy) In(now time.Time) []strategy.Signal {
	seen, days := make(map[int64][]candle.Candle), make(map[int64][]candle.Candle)
	for _, id := range s.ids {
		seen[id] = s.cache.Last(candle.TF15m, id, 100)
		days[id] = s.cache.Last(candle.TF1d, id, 100)
	}
	s.seen[now.UTC()], s.days[now.UTC()] = seen, days

	var signals []strategy.Signal
	for _, id := range s.enter[now.UTC()] {
		signals = append(signals, strategy.Signal{InstrumentID: id, Action: strategy.Enter, Side: s.side, StopPaise: s.stop[now.UTC()], Reason: "in"})
	}
	return signals
}

func (s *spyStrategy) Out(now time.Time, instrumentIDs []int64) []strategy.Signal {
	s.asked[now.UTC()] = slices.Sorted(slices.Values(instrumentIDs))

	var signals []strategy.Signal
	other := strategy.Long
	if s.side == strategy.Long {
		other = strategy.Short
	}
	for _, id := range s.ids { // no trade is on this side, so none of these may close one
		signals = append(signals, strategy.Signal{InstrumentID: id, Action: strategy.Exit, Side: other, Reason: "wrong side"})
	}
	for _, id := range s.exit[now.UTC()] {
		signals = append(signals, strategy.Signal{InstrumentID: id, Action: strategy.Exit, Side: s.side, Reason: "out"})
	}
	return signals
}

// TestExecute replays a Friday and the Monday after it: In is called once at
// the end of every session minute and sees every instrument's candles up to
// that minute, never later ones. The official 1d candle replaces the built one
// only once its day is over. An entry opens a trade and an exit closes it,
// each at the open of the instrument's next 1m candle, the next session's if
// need be; without one it is dropped. A trade also closes when a candle hits its
// stop, the one it entered on included. No trade opens from 15:15 on, when open
// shorts are bought back. Running again replaces the trades. Out is
// asked only about instruments with an open trade. A day without 1m
// candles or in a year without a holiday list is an error and keeps them.
func TestExecute(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)

	// The test instruments use exchange tokens no real contract has.
	tokens := []int64{900000304, 900000305}
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM backtests WHERE strategy = 'spy'`) // and its entries
		_, _ = pool.Exec(context.Background(), `DELETE FROM candles WHERE instrument_id IN
			(SELECT id FROM instruments WHERE exchange_token = ANY($1))`, tokens)
		_, _ = pool.Exec(context.Background(), `DELETE FROM candle_syncs WHERE instrument_id IN
			(SELECT id FROM instruments WHERE exchange_token = ANY($1))`, tokens)
		_, _ = pool.Exec(context.Background(), `DELETE FROM instruments WHERE exchange_token = ANY($1)`, tokens)
	}
	cleanup()
	t.Cleanup(cleanup)
	ids := make([]int64, len(tokens))
	for i, token := range tokens {
		if err := pool.QueryRow(ctx, `INSERT INTO instruments
			(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
			VALUES ('NSE_EQ', $1, $2, 'EQ', 5, 1) RETURNING id`, token, fmt.Sprintf("ZZEXECUTE%d", i)).Scan(&ids[i]); err != nil {
			t.Fatalf("insert instrument: %v", err)
		}
	}

	at := func(day, hour, minute int) time.Time {
		return time.Date(2026, time.December, day, hour, minute, 0, 0, config.IST)
	}
	// Full sessions on Friday 4 and Monday 7 December: the close is the minute
	// of the session, the open 1000 more (so a fill shows which it used), the
	// volume 1. The second instrument has no 09:16 candle,
	// and on Monday no 09:15 one either.
	for _, open := range []time.Time{at(4, 9, 15), at(7, 9, 15)} {
		if _, err := pool.Exec(ctx, `INSERT INTO candles
			SELECT id, '1m', $2::timestamptz + n * interval '1 minute', 1000 + n, 1000 + n, n, n, 1
			FROM unnest($1::bigint[]) AS id, generate_series(0, 374) AS n
			WHERE NOT (id = $3 AND (n = 1 OR n = 0 AND $2 = $4::timestamptz))`, ids, open, ids[1], at(7, 9, 15)); err != nil {
			t.Fatalf("insert 1m candles: %v", err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO candles
		SELECT id, '15m', $2, 7, 7, 7, 7, 15 FROM unnest($1::bigint[]) AS id`, ids, at(3, 15, 15)); err != nil {
		t.Fatalf("insert warm-up candles: %v", err)
	}

	// Friday's official day candle, for the first instrument only.
	if _, err := pool.Exec(ctx, `INSERT INTO candles VALUES ($1, '1d', $2, 0, 374, 0, 999, 380)`, ids[0], at(4, 0, 0)); err != nil {
		t.Fatalf("insert 1d candle: %v", err)
	}

	if _, err := pool.Exec(ctx, `INSERT INTO candle_syncs (instrument_id, timeframe, synced_from, synced_to)
		SELECT id, '1m', $2, $2 FROM unnest($1::bigint[]) AS id`, ids, at(7, 15, 29)); err != nil {
		t.Fatalf("insert syncs: %v", err)
	}

	spy := &spyStrategy{
		ids:  ids,
		side: strategy.Long,
		seen: make(map[time.Time]map[int64][]candle.Candle),
		days: make(map[time.Time]map[int64][]candle.Candle),
		enter: map[time.Time][]int64{
			at(4, 9, 17).UTC():  {ids[0], ids[1]},
			at(4, 9, 20).UTC():  {ids[0]},         // already open: ignored
			at(7, 9, 16).UTC():  {ids[0], ids[1]}, // both are exiting; the second next trades at 09:17
			at(7, 15, 20).UTC(): {ids[1]},         // too late: dropped
		},
		asked: make(map[time.Time][]int64),
		exit: map[time.Time][]int64{
			at(4, 9, 16).UTC():  {ids[0]}, // nothing open: ignored
			at(4, 15, 30).UTC(): {ids[1]}, // waits for Monday
			at(7, 9, 16).UTC():  {ids[0]}, // open since Friday; enters again in the same minute
			at(7, 10, 0).UTC():  {ids[1]},
			at(7, 15, 30).UTC(): {ids[0]}, // no candle left: stays open
		},
	}
	registry := strategy.NewRegistry()
	if err := registry.Register("spy", strategy.Definition{
		Factory: func(_ json.RawMessage, _ []int64, cache *candle.Cache) (strategy.Strategy, error) {
			spy.cache = cache
			return spy, nil
		},
	}); err != nil {
		t.Fatal(err)
	}
	h := &handler{pool: pool, queries: db.New(pool), strategyRegistry: registry}
	date := func(day int) time.Time { return time.Date(2026, time.December, day, 0, 0, 0, 0, time.UTC) } // as a date column reads

	b, err := h.queries.CreateBacktest(ctx, db.CreateBacktestParams{
		Strategy: "spy", Params: []byte(`{}`), InstrumentIds: ids, FromDate: date(4), ToDate: date(7),
		AmountPerTradePaise: 2100, // two shares up to 1050 each, one up to 2100
	})
	if err != nil {
		t.Fatalf("CreateBacktest: %v", err)
	}
	if err := h.execute(ctx, b); err != nil {
		t.Fatalf("execute: %v", err)
	}

	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/:id/run", h.run)
	r.GET("/:id/trades", h.listTrades)
	do := func(method, action string) *httptest.ResponseRecorder {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequestWithContext(ctx, method, fmt.Sprintf("/%d/%s", b.ID, action), nil))
		return w
	}

	checkTrades := func(when string, want []string) {
		t.Helper()
		rows, err := h.queries.ListBacktestTrades(ctx, b.ID)
		if err != nil {
			t.Fatalf("%s: ListBacktestTrades: %v", when, err)
		}
		var got []string
		for _, r := range rows {
			line := fmt.Sprint(r.Tradingsymbol, " ", r.Side, " ", r.EnteredAt.In(config.IST).Format("02 15:04"), " ", r.Quantity, "x", r.EntryPricePaise, " ", r.EntryReason)
			if r.ExitedAt != nil && r.ExitPricePaise != nil && r.ExitReason != nil {
				line += fmt.Sprint(" -> ", r.ExitedAt.In(config.IST).Format("02 15:04"), " ", *r.ExitPricePaise, " ", *r.ExitReason)
			} else if r.ExitedAt != nil || r.ExitPricePaise != nil || r.ExitReason != nil {
				line += " -> half an exit"
			}
			got = append(got, line)
		}
		if !slices.Equal(got, want) {
			t.Errorf("%s: trades = %q, want %q", when, got, want)
		}
	}
	longs := []string{
		"ZZEXECUTE0 long 04 09:17 2x1002 in -> 07 09:16 1001 out",
		"ZZEXECUTE1 long 04 09:17 2x1002 in -> 07 09:17 1002 out",
		"ZZEXECUTE0 long 07 09:16 2x1001 in", // still open at the end
		"ZZEXECUTE1 long 07 09:17 2x1002 in -> 07 10:00 1045 out",
	}
	checkTrades("first run", longs)

	if w := do(http.MethodPost, "run"); w.Code != http.StatusNoContent {
		t.Errorf("run again: %d %s, want 204", w.Code, w.Body)
	}
	checkTrades("second run", longs)

	var body struct {
		Trades []tradeResponse `json:"trades"`
		Stats  *statsResponse  `json:"stats"`
	}
	w := do(http.MethodGet, "trades")
	if err := json.Unmarshal(w.Body.Bytes(), &body); err != nil || w.Code != http.StatusOK || len(body.Trades) != 4 {
		t.Fatalf("list trades: %d %s, want 200 and 4 trades", w.Code, w.Body)
	}
	if got := body.Trades[0]; got.Segment != "NSE_EQ" || got.PnLPaise == nil || got.Quantity != 2 || *got.PnLPaise != -1540 { // two shares from 1002 to 1001, and 1538 of delivery charges
		t.Errorf("first trade = %+v, want NSE_EQ, 2 shares and a P&L of -1540", got)
	}
	if got := body.Trades[2]; got.ExitedAt != nil || got.ChargesPaise != nil || got.PnLPaise != nil {
		t.Errorf("open trade = %+v, want no exit, charges or P&L", got)
	}

	if body.Stats == nil || body.Stats.ClosedTrades != 3 || body.Stats.OpenTrades != 1 {
		t.Errorf("stats = %+v, want 3 closed trades and 1 open", body.Stats)
	}

	for now, want := range map[time.Time][]int64{
		at(4, 9, 17): nil, // both signals come after Out and fill in the next minute
		at(4, 9, 18): ids,
		at(7, 9, 16): ids, // the second's exit from Friday still waits
		at(7, 10, 0): ids,
		at(7, 10, 1): {ids[0]},
	} {
		if got := spy.asked[now.UTC()]; !slices.Equal(got, want) {
			t.Errorf("Out at %s asked about %v, want %v", now, got, want)
		}
	}

	if len(spy.seen) != 2*375 {
		t.Errorf("In called at %d different times, want %d", len(spy.seen), 2*375)
	}
	for _, day := range []int{4, 7} {
		for now := at(day, 9, 16); !now.After(at(day, 15, 30)); now = now.Add(time.Minute) {
			if _, ok := spy.seen[now.UTC()]; !ok {
				t.Fatalf("In not called at %s", now)
			}
		}
	}

	tests := []struct {
		name    string
		now     time.Time
		id      int64
		candles int // in the cache, the warm-up one included
		start   time.Time
		last    int64
		volume  int64
	}{
		{"first minute", at(4, 9, 16), ids[0], 2, at(4, 9, 15), 0, 1},
		{"second minute", at(4, 9, 17), ids[0], 2, at(4, 9, 15), 1, 2},
		{"missing minute", at(4, 9, 17), ids[1], 2, at(4, 9, 15), 0, 1},
		{"after the missing minute", at(4, 9, 18), ids[1], 2, at(4, 9, 15), 2, 2},
		{"candle complete", at(4, 9, 30), ids[0], 2, at(4, 9, 15), 14, 15},
		{"next candle", at(4, 9, 31), ids[0], 3, at(4, 9, 30), 15, 1},
		{"session end", at(4, 15, 30), ids[0], 26, at(4, 15, 15), 374, 15},
		{"next session", at(7, 9, 16), ids[0], 27, at(7, 9, 15), 0, 1},
	}
	for _, tt := range tests {
		got := spy.seen[tt.now.UTC()][tt.id]
		if len(got) != tt.candles {
			t.Errorf("%s: %d candles, want %d", tt.name, len(got), tt.candles)
			continue
		}
		if last := got[len(got)-1]; !last.StartAt.Equal(tt.start) || last.ClosePaise != tt.last || last.Volume != tt.volume {
			t.Errorf("%s: newest candle = %+v, want start %s, close %d, volume %d", tt.name, last, tt.start, tt.last, tt.volume)
		}
	}

	dayTests := []struct {
		name string
		now  time.Time
		id   int64
		want []int64 // closes, oldest first
	}{
		{"built during the day", at(4, 9, 17), ids[0], []int64{1}},
		{"last trade at the close", at(4, 15, 30), ids[0], []int64{374}},
		{"official the next session", at(7, 9, 16), ids[0], []int64{999, 0}},
		{"none stored: the built one stays", at(7, 9, 18), ids[1], []int64{374, 2}},
	}
	for _, tt := range dayTests {
		var got []int64
		for _, c := range spy.days[tt.now.UTC()][tt.id] {
			got = append(got, c.ClosePaise)
		}
		if !slices.Equal(got, tt.want) {
			t.Errorf("1d %s: closes = %v, want %v", tt.name, got, tt.want)
		}
	}

	if _, err := pool.Exec(ctx, `DELETE FROM candles
		WHERE instrument_id = $1 AND timeframe = '1m' AND start_at = $2`, ids[0], at(7, 15, 14)); err != nil {
		t.Fatalf("delete a candle: %v", err)
	}

	// The same days with shorts, which never stay open overnight.
	longSpy := *spy
	spy.side = strategy.Short
	spy.enter = map[time.Time][]int64{
		at(4, 10, 0).UTC():  {ids[0]},
		at(4, 15, 14).UTC(): {ids[1]}, // fills in the last candle that may open a trade
		at(4, 15, 15).UTC(): {ids[0]}, // too late: dropped, not kept for Monday
		at(7, 9, 20).UTC():  {ids[0]},
		at(7, 15, 14).UTC(): {ids[0]}, // has no 15:14 candle, and 15:15 is too late
		at(7, 11, 0).UTC():  {ids[1]},
		at(7, 13, 0).UTC():  {ids[1]},
	}
	spy.stop = map[time.Time]int64{
		at(7, 11, 0).UTC(): 1200, // the 12:35 candle reaches it
		at(7, 13, 0).UTC(): 1000, // the entry fills past it, at 1225
	}
	spy.exit = map[time.Time][]int64{at(7, 9, 30).UTC(): {ids[0]}}
	spy.asked = make(map[time.Time][]int64)
	if err := h.execute(ctx, b); err != nil {
		t.Fatalf("execute with shorts: %v", err)
	}
	checkTrades("shorts", []string{
		"ZZEXECUTE0 short 04 10:00 2x1045 in -> 04 15:15 359 square-off", // the close of the 15:14 candle
		"ZZEXECUTE1 short 04 15:14 1x1359 in -> 04 15:15 359 square-off",
		"ZZEXECUTE0 short 07 09:20 2x1005 in -> 07 09:30 1015 out",
		"ZZEXECUTE1 short 07 11:00 1x1105 in -> 07 12:35 1200 stop loss",
		"ZZEXECUTE1 short 07 13:00 1x1225 in -> 07 13:00 1225 stop loss",
	})
	for now, want := range map[time.Time][]int64{
		at(4, 15, 14): {ids[0]},
		at(4, 15, 15): nil, // both were just squared off
		at(7, 12, 35): {ids[1]},
		at(7, 12, 36): nil, // stopped out
		at(7, 13, 1):  nil, // and again, in the candle it entered on
	} {
		if got := spy.asked[now.UTC()]; !slices.Equal(got, want) {
			t.Errorf("shorts: Out at %s asked about %v, want %v", now, got, want)
		}
	}

	// With 1% slippage every fill is worse: a short sells for less and is bought
	// back for more, on a square-off, an exit and a stop.
	slipped := b
	slipped.SlippageBps = 100
	if err := h.execute(ctx, slipped); err != nil {
		t.Fatalf("execute with slippage: %v", err)
	}
	checkTrades("slippage", []string{
		"ZZEXECUTE0 short 04 10:00 2x1034 in -> 04 15:15 363 square-off",
		"ZZEXECUTE1 short 04 15:14 1x1345 in -> 04 15:15 363 square-off",
		"ZZEXECUTE0 short 07 09:20 2x994 in -> 07 09:30 1026 out",
		"ZZEXECUTE1 short 07 11:00 1x1093 in -> 07 12:35 1212 stop loss",
		"ZZEXECUTE1 short 07 13:00 1x1212 in -> 07 13:00 1238 stop loss",
	})
	*spy = longSpy

	small := b
	small.AmountPerTradePaise = 1000 // less than one share at any entry
	if err := h.execute(ctx, small); err != nil {
		t.Fatalf("execute with a small amount: %v", err)
	}
	if rows, err := h.queries.ListBacktestTrades(ctx, b.ID); err != nil || len(rows) != 0 {
		t.Errorf("small amount: %d trades, %v, want none", len(rows), err)
	}
	if err := h.execute(ctx, b); err != nil { // the trades the failed run below must keep
		t.Fatalf("execute again: %v", err)
	}

	b.ToDate = date(8) // a trading day with no candles
	if err := h.execute(ctx, b); !errors.Is(err, errCannotRun) || !strings.Contains(err.Error(), "2026-12-08") {
		t.Errorf("execute with a day missing: %v, want errCannotRun for that day", err)
	}
	checkTrades("failed run", longs)

	b.ToDate = date(7)
	setSync := func(to time.Time) {
		t.Helper()
		if _, err := pool.Exec(ctx, `UPDATE candle_syncs SET synced_to = $2 WHERE instrument_id = $1`, ids[1], to); err != nil {
			t.Fatalf("set the sync: %v", err)
		}
	}
	setSync(at(4, 15, 29)) // Monday has only live candles
	if err := h.execute(ctx, b); !errors.Is(err, errCannotRun) || !strings.Contains(err.Error(), "ZZEXECUTE1 are not synced up to 2026-12-07") {
		t.Errorf("execute with a day not synced: %v, want errCannotRun for that day", err)
	}
	checkTrades("run with a day not synced", longs)
	setSync(at(7, 15, 29))

	if _, err := pool.Exec(ctx, `UPDATE candles SET open_paise = 0
		WHERE instrument_id = $1 AND timeframe = '1m' AND start_at = $2`, ids[0], at(4, 10, 0)); err != nil {
		t.Fatalf("clear an open: %v", err)
	}
	if err := h.execute(ctx, b); !errors.Is(err, errCannotRun) || !strings.Contains(err.Error(), "2026-12-04 10:00") {
		t.Errorf("execute with an open of 0: %v, want errCannotRun for that candle", err)
	}
	checkTrades("run with an open of 0", longs)

	b.FromDate, b.ToDate = date(31).AddDate(-6, 0, 0), date(4) // 2020 has no holiday list
	if err := h.execute(ctx, b); !errors.Is(err, errCannotRun) || !strings.Contains(err.Error(), "no holiday list for 2020") {
		t.Errorf("execute in a year without holidays: %v, want errCannotRun for 2020", err)
	}
}
