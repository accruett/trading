//go:build integration

package runs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// newTestRun saves a paper run with one instrument, in a transaction that is
// rolled back when the test ends.
func newTestRun(t *testing.T) (tx pgx.Tx, run db.StrategyRun, instrumentID int64) {
	t.Helper()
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
	tx, err = pool.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	queries := db.New(tx)

	// The test instrument uses an exchange token no real contract has.
	if err := tx.QueryRow(ctx, `INSERT INTO instruments
		(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
		VALUES ('NSE_EQ', 900000402, 'ZZRUNTRADE', 'EQ', 5, 1) RETURNING id`).Scan(&instrumentID); err != nil {
		t.Fatalf("insert instrument: %v", err)
	}
	slippageBps := int64(5)
	run, err = queries.CreateStrategyRun(ctx, db.CreateStrategyRunParams{
		Strategy: "macross", Mode: modePaper, Params: json.RawMessage(`{}`),
		InstrumentIds: []int64{instrumentID}, AmountPerTradePaise: 1000000, SlippageBps: &slippageBps,
		MaxTradesPerDay: 10, MaxTotalAmountPaise: 10000000,
	})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	return tx, run, instrumentID
}

// TestEnter: a signal is saved as a trade, a repeated one is ignored while that
// trade is open, and once it is closed the next signal opens another. The run
// keeps each trade it opens, and after a restart loads the open ones and those
// closed today. It works in a transaction that is rolled back.
func TestEnter(t *testing.T) {
	ctx := context.Background()
	tx, run, instrumentID := newTestRun(t)
	queries := db.New(tx)

	now := time.Date(2026, 12, 30, 10, 5, 1, 0, config.IST)
	session, ok := calendar.SessionOn(now)
	if !ok {
		t.Fatal("no session on the test day")
	}
	// The older candle has another price: the newest one counts.
	cache := candle.NewCache()
	for i, price := range []int64{90000, 100000} {
		cache.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{
			InstrumentID: instrumentID, StartAt: now.Truncate(time.Minute).Add(time.Duration(i-1) * time.Minute), ClosePaise: price,
		}})
	}
	m := NewManager(queries, cache, slog.New(slog.DiscardHandler))
	t.Cleanup(m.Stop)
	r := &ActiveRun{Row: run}
	enter := func(at time.Time) {
		signal := strategy.Signal{InstrumentID: instrumentID, Action: strategy.Enter, Side: strategy.Long, StopPaise: 98000, Reason: "test entry"}
		m.enter(r, signal, session, at, slog.New(slog.DiscardHandler))
	}
	trades := func() (n int) {
		t.Helper()
		if err := tx.QueryRow(ctx, `SELECT count(*) FROM strategy_run_trades WHERE strategy_run_id = $1`, run.ID).Scan(&n); err != nil {
			t.Fatalf("count trades: %v", err)
		}
		return n
	}

	enter(now)
	var side, reason string
	var quantity, price, stop int64
	var signalAt, enteredAt time.Time
	var exitedAt *time.Time
	if err := tx.QueryRow(ctx, `SELECT side, quantity, signal_at, entered_at, entry_price_paise, entry_reason, stop_paise, exited_at
		FROM strategy_run_trades WHERE strategy_run_id = $1 AND instrument_id = $2`, run.ID, instrumentID).
		Scan(&side, &quantity, &signalAt, &enteredAt, &price, &reason, &stop, &exitedAt); err != nil {
		t.Fatalf("read the trade: %v", err)
	}
	if side != "long" || quantity != 9 || price != 100050 || reason != "test entry" || stop != 98000 ||
		!signalAt.Equal(now) || !enteredAt.Equal(now) || exitedAt != nil {
		t.Errorf("trade = %s %d at %d, %q, stop %d, signal %v, entered %v, exited %v",
			side, quantity, price, reason, stop, signalAt, enteredAt, exitedAt)
	}

	enter(now.Add(time.Second))
	if n := trades(); n != 1 {
		t.Errorf("%d trades after a repeated signal, want 1", n)
	}
	if len(r.trades) != 1 || r.trades[0].InstrumentID != instrumentID || !r.trades[0].SignalAt.Equal(now) {
		t.Errorf("the run keeps %+v, want the one trade", r.trades)
	}

	if _, err := tx.Exec(ctx, `UPDATE strategy_run_trades SET exited_at = $2 WHERE strategy_run_id = $1`, run.ID, now.Add(2*time.Second)); err != nil {
		t.Fatalf("close the trade: %v", err)
	}
	enter(now.Add(3 * time.Second))
	if n := trades(); n != 2 {
		t.Errorf("%d trades after the first one closed, want 2", n)
	}
	if len(r.trades) != 2 {
		t.Errorf("the run keeps %d trades, want 2", len(r.trades))
	}

	// The first trade is closed, the second one open.
	for _, tt := range []struct {
		name string
		day  time.Time
		want int
	}{
		{"the same day", now, 2},
		{"the next day", now.AddDate(0, 0, 1), 1},
	} {
		loaded, err := queries.ListCurrentStrategyRunTrades(ctx, db.ListCurrentStrategyRunTradesParams{
			StrategyRunID: run.ID, ClosedSince: calendar.DayStart(tt.day),
		})
		if err != nil {
			t.Fatalf("%s: list trades: %v", tt.name, err)
		}
		if len(loaded) != tt.want || loaded[len(loaded)-1].ExitedAt != nil {
			t.Errorf("%s: loaded %+v, want %d with the open one last", tt.name, loaded, tt.want)
		}
	}
}

// swapStrategy exits its long and enters it again on every call, and records
// the trades In was given.
type swapStrategy struct {
	instrumentID int64
	inTrades     []strategy.Trade
}

func (s *swapStrategy) In(_ time.Time, trades []strategy.Trade) []strategy.Signal {
	s.inTrades = trades
	return []strategy.Signal{{InstrumentID: s.instrumentID, Action: strategy.Enter, Side: strategy.Long, Reason: "test entry"}}
}

func (s *swapStrategy) Out(time.Time, []strategy.Trade) []strategy.Signal {
	return []strategy.Signal{{InstrumentID: s.instrumentID, Action: strategy.Exit, Side: strategy.Long, Reason: "test exit"}}
}
func (*swapStrategy) GetBackdatedCandleCount() map[candle.TimeFrame]int { return nil }

// TestExit: an exit signal closes the open trade before the entries of the same
// call, but not without a recent price or for the other side. Once the run is
// stopped, no trade closes or opens.
func TestExit(t *testing.T) {
	ctx := context.Background()
	tx, run, instrumentID := newTestRun(t)
	queries := db.New(tx)
	log := slog.New(slog.DiscardHandler)

	now := time.Date(2026, 12, 30, 10, 5, 1, 0, config.IST)
	cache := candle.NewCache()
	cache.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{
		InstrumentID: instrumentID, StartAt: now.Truncate(time.Minute), ClosePaise: 100000,
	}})
	m := NewManager(queries, cache, log)
	t.Cleanup(m.Stop)
	s := &swapStrategy{instrumentID: instrumentID}
	r := &ActiveRun{Row: run, Strategy: s}

	m.callStrategy(r, now, log) // nothing to exit yet
	if len(r.trades) != 1 || r.trades[0].ExitedAt != nil {
		t.Fatalf("trades after the first call = %+v, want one open", r.trades)
	}

	m.exit(r, strategy.Signal{InstrumentID: instrumentID, Side: strategy.Short}, now, log)
	m.exit(r, strategy.Signal{InstrumentID: instrumentID, Side: strategy.Long}, now.Add(5*time.Minute), log)
	if r.trades[0].ExitedAt != nil {
		t.Fatal("an exit for the other side, or without a recent price, closed the trade")
	}

	later := now.Add(time.Second)
	m.callStrategy(r, later, log)
	if len(r.trades) != 2 || r.trades[1].ExitedAt != nil {
		t.Fatalf("trades after the second call = %+v, want a closed and an open one", r.trades)
	}
	// 5 bps of slippage below 100000.
	if got := r.trades[0]; got.ExitedAt == nil || !got.ExitedAt.Equal(later) || *got.ExitPricePaise != 99950 || *got.ExitReason != "test exit" {
		t.Errorf("closed trade = %+v, want it closed at 99950", got)
	}
	if len(s.inTrades) != 1 || s.inTrades[0].IsOpen() {
		t.Errorf("In got %+v, want the trade that Out just closed", s.inTrades)
	}

	// As if the answer of the first exit got lost: the run still has the trade
	// open. Its saved exit stays, and the run gets it.
	r.trades[0].ExitedAt = nil
	m.exit(r, strategy.Signal{InstrumentID: instrumentID, Side: strategy.Long, Reason: "again"}, later.Add(time.Second), log)
	if got := r.trades[0]; got.ExitedAt == nil || !got.ExitedAt.Equal(later) || *got.ExitReason != "test exit" {
		t.Errorf("trade after exiting it twice = %+v, want the first exit", got)
	}

	if _, err := queries.StopStrategyRun(ctx, run.ID); err != nil {
		t.Fatalf("stop the run: %v", err)
	}
	m.callStrategy(r, later.Add(time.Second), log)
	if len(r.trades) != 2 || r.trades[1].ExitedAt != nil {
		t.Errorf("trades after the stop = %+v, want the open one unchanged", r.trades)
	}

	r.trades = nil
	if _, err := tx.Exec(ctx, `UPDATE strategy_run_trades SET exited_at = $2 WHERE strategy_run_id = $1`, run.ID, later); err != nil {
		t.Fatalf("close the trades: %v", err)
	}
	m.callStrategy(r, later.Add(2*time.Second), log)
	if len(r.trades) != 0 {
		t.Errorf("a stopped run opened %+v", r.trades)
	}
}

// watchStrategy gives no signals and records the trades Out was given.
type watchStrategy struct{ outTrades []strategy.Trade }

func (*watchStrategy) In(time.Time, []strategy.Trade) []strategy.Signal { return nil }

func (s *watchStrategy) Out(_ time.Time, trades []strategy.Trade) []strategy.Signal {
	s.outTrades = trades
	return nil
}
func (*watchStrategy) GetBackdatedCandleCount() map[candle.TimeFrame]int { return nil }

// TestStopLoss: a trade closes once the price reaches its stop, at that price
// and not at the stop, before the strategy is called. It needs a recent price.
func TestStopLoss(t *testing.T) {
	for _, tt := range []struct {
		side                         strategy.Side
		stop, before, past, wantExit int64
	}{
		// 5 bps of slippage: 48.5 paise, rounded up, below 97000.
		{strategy.Long, 98000, 98001, 97000, 96951},
		// 51.5 paise, rounded up, above 103000.
		{strategy.Short, 102000, 101999, 103000, 103052},
	} {
		t.Run(string(tt.side), func(t *testing.T) {
			tx, run, instrumentID := newTestRun(t)
			log := slog.New(slog.DiscardHandler)

			now := time.Date(2026, 12, 30, 10, 5, 1, 0, config.IST)
			session, ok := calendar.SessionOn(now)
			if !ok {
				t.Fatal("no session on the test day")
			}
			cache := candle.NewCache()
			setPrice := func(paise int64) {
				cache.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{
					InstrumentID: instrumentID, StartAt: now.Truncate(time.Minute), ClosePaise: paise,
				}})
			}
			m := NewManager(db.New(tx), cache, log)
			t.Cleanup(m.Stop)
			s := &watchStrategy{}
			r := &ActiveRun{Row: run, Strategy: s}

			setPrice(100000)
			m.enter(r, strategy.Signal{InstrumentID: instrumentID, Side: tt.side, StopPaise: tt.stop}, session, now, log)

			setPrice(tt.before)
			m.callStrategy(r, now.Add(time.Second), log)
			setPrice(tt.past)
			m.callStrategy(r, now.Add(5*time.Minute), log) // the price is too old
			if len(r.trades) != 1 || r.trades[0].ExitedAt != nil {
				t.Fatalf("trades = %+v, want one still open", r.trades)
			}

			hitAt := now.Add(2 * time.Second)
			m.callStrategy(r, hitAt, log)
			got := r.trades[0]
			if got.ExitedAt == nil || !got.ExitedAt.Equal(hitAt) || *got.ExitPricePaise != tt.wantExit || *got.ExitReason != "stop loss" {
				t.Errorf("trade = %+v, want it closed at %d", got, tt.wantExit)
			}
			if len(s.outTrades) != 1 || s.outTrades[0].IsOpen() {
				t.Errorf("Out got %+v, want the stopped trade as closed", s.outTrades)
			}
		})
	}
}

// TestFailedWrite: after a failed trade write the run does nothing more in that
// call, and loads its trades again in the next one, so a trade that was saved
// after all is still checked against its stop.
func TestFailedWrite(t *testing.T) {
	tx, run, instrumentID := newTestRun(t)
	queries := db.New(tx)
	log := slog.New(slog.DiscardHandler)

	now := time.Date(2026, 12, 30, 10, 5, 1, 0, config.IST)
	session, ok := calendar.SessionOn(now)
	if !ok {
		t.Fatal("no session on the test day")
	}
	cache := candle.NewCache()
	cache.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{
		InstrumentID: instrumentID, StartAt: now.Truncate(time.Minute), ClosePaise: 100000,
	}})
	m := NewManager(queries, cache, log)
	t.Cleanup(m.Stop)
	stopped := NewManager(queries, cache, log) // every query of it fails
	stopped.Stop()
	r := &ActiveRun{Row: run, Strategy: &watchStrategy{}}
	signal := strategy.Signal{InstrumentID: instrumentID, Side: strategy.Long, StopPaise: 98000}

	stopped.enter(r, signal, session, now, log)
	if !r.stale {
		t.Fatal("a failed entry did not mark the trades stale")
	}
	m.enter(r, signal, session, now, log)
	if len(r.trades) != 0 {
		t.Fatalf("a stale run opened %+v", r.trades)
	}

	// As if the answer of a saved entry got lost: the run does not have the trade.
	r.stale = false
	m.enter(r, signal, session, now, log)
	r.trades = nil
	m.enter(r, signal, session, now, log)
	if !r.stale {
		t.Fatal("an open trade the run does not know did not mark the trades stale")
	}
	stopped.callStrategy(r, now, log)
	if !r.stale {
		t.Fatal("a failed load left the trades not stale")
	}
	cache.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{
		InstrumentID: instrumentID, StartAt: now.Truncate(time.Minute), ClosePaise: 97000,
	}})
	m.callStrategy(r, now, log)
	if r.stale || len(r.trades) != 1 || r.trades[0].ExitedAt == nil {
		t.Fatalf("trades = %+v, stale %v, want the lost trade stopped out", r.trades, r.stale)
	}

	r.trades[0].ExitedAt = nil
	stopped.closeTrade(r, r.trades[0], 97000, "test exit", now, log)
	if !r.stale {
		t.Error("a failed exit did not mark the trades stale")
	}
}

// TestSquareOff: an open short is bought back from 15:15 on, or the next
// morning if it was still open, once there is a recent price. A long stays open.
func TestSquareOff(t *testing.T) {
	at := func(day, hour, minute, sec int) time.Time {
		return time.Date(2026, 12, day, hour, minute, sec, 0, config.IST)
	}
	for _, tt := range []struct {
		name       string
		side       strategy.Side
		now        time.Time
		wantClosed bool
	}{
		{"short before the square-off", strategy.Short, at(30, 15, 14, 59), false},
		{"short at the square-off", strategy.Short, at(30, 15, 15, 0), true},
		{"short in the last second", strategy.Short, at(30, 15, 29, 59), true},
		{"short the next morning", strategy.Short, at(31, 9, 15, 5), true},
		{"long at the square-off", strategy.Long, at(30, 15, 15, 0), false},
		{"long the next morning", strategy.Long, at(31, 9, 15, 5), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			tx, run, instrumentID := newTestRun(t)
			log := slog.New(slog.DiscardHandler)

			enteredAt := at(30, 10, 0, 0)
			session, ok := calendar.SessionOn(enteredAt)
			if !ok {
				t.Fatal("no session on the test day")
			}
			cache := candle.NewCache()
			addCandle := func(at time.Time) {
				cache.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{
					InstrumentID: instrumentID, StartAt: at.Truncate(time.Minute), ClosePaise: 100000,
				}})
			}
			m := NewManager(db.New(tx), cache, log)
			t.Cleanup(m.Stop)
			r := &ActiveRun{Row: run, Strategy: &watchStrategy{}}

			addCandle(enteredAt)
			m.enter(r, strategy.Signal{InstrumentID: instrumentID, Side: tt.side}, session, enteredAt, log)

			m.callStrategy(r, tt.now, log) // the only price is from the entry
			if len(r.trades) != 1 || r.trades[0].ExitedAt != nil {
				t.Fatalf("trades without a recent price = %+v, want one open", r.trades)
			}

			addCandle(tt.now)
			m.callStrategy(r, tt.now, log)
			got := r.trades[0]
			if closed := got.ExitedAt != nil; closed != tt.wantClosed {
				t.Fatalf("closed = %v, want %v", closed, tt.wantClosed)
			}
			// 5 bps of slippage above 100000: closing a short is a buy.
			if tt.wantClosed && (*got.ExitPricePaise != 100050 || *got.ExitReason != "square-off") {
				t.Errorf("trade = %+v, want it squared off at 100050", got)
			}
		})
	}
}

// TestEnterLimit: a run at its trades per day opens no other trade that day.
func TestEnterLimit(t *testing.T) {
	tx, run, instrumentID := newTestRun(t)
	run.MaxTradesPerDay = 1
	log := slog.New(slog.DiscardHandler)

	now := time.Date(2026, 12, 30, 10, 5, 1, 0, config.IST)
	cache := candle.NewCache()
	cache.Set(candle.Message{TimeFrame: candle.TF1m, Candle: candle.Candle{
		InstrumentID: instrumentID, StartAt: now.Truncate(time.Minute), ClosePaise: 100000,
	}})
	m := NewManager(db.New(tx), cache, log)
	t.Cleanup(m.Stop)
	r := &ActiveRun{Row: run, Strategy: &swapStrategy{instrumentID: instrumentID}}

	m.callStrategy(r, now, log)                  // opens the trade
	m.callStrategy(r, now.Add(time.Second), log) // closes it and wants the next
	if len(r.trades) != 1 || r.trades[0].ExitedAt == nil {
		t.Errorf("trades = %+v, want only the closed one", r.trades)
	}
}

// TestListTrades: the endpoint returns a run's closed and open trades, newest
// first, with the P&L of the closed one and the totals, and an empty list for a
// run that does not exist.
func TestListTrades(t *testing.T) {
	ctx := context.Background()
	tx, run, instrumentID := newTestRun(t)
	entered := time.Date(2026, 12, 30, 10, 5, 1, 0, config.IST)
	if _, err := tx.Exec(ctx, `INSERT INTO strategy_run_trades (strategy_run_id, instrument_id, side, quantity,
		signal_at, entered_at, entry_price_paise, entry_reason, stop_paise, exited_at, exit_price_paise, exit_reason)
		VALUES ($1, $2, 'long', 9, $3, $3, 100050, 'first', 98000, $4, 101000, 'stop loss'),
			($1, $2, 'short', 5, $4, $4, 101000, 'second', 0, NULL, NULL, NULL)`,
		run.ID, instrumentID, entered, entered.Add(time.Hour)); err != nil {
		t.Fatalf("insert trades: %v", err)
	}

	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterRoutes(router.Group("/api/v1"), db.New(tx), newRegistry(t))
	list := func(id int64) ([]tradeResponse, totalsResponse) {
		t.Helper()
		w := httptest.NewRecorder()
		router.ServeHTTP(w, httptest.NewRequestWithContext(ctx, http.MethodGet,
			fmt.Sprintf("/api/v1/strategy-runs/%d/trades", id), nil))
		var got struct {
			Trades []tradeResponse `json:"trades"`
			Totals totalsResponse  `json:"totals"`
		}
		if err := json.Unmarshal(w.Body.Bytes(), &got); err != nil || w.Code != http.StatusOK || got.Trades == nil {
			t.Fatalf("trades of run %d: %d %s, want 200 with a list", id, w.Code, w.Body)
		}
		return got.Trades, got.Totals
	}

	trades, totals := list(run.ID)
	if len(trades) != 2 {
		t.Fatalf("%d trades, want 2", len(trades))
	}
	open, closed := trades[0], trades[1]
	if open.Side != "short" || open.EntryReason != "second" || open.ExitedAt != nil ||
		open.ExitPricePaise != nil || open.ExitReason != nil ||
		open.ChargesPaise != nil || open.PnLPaise != nil || open.PnLPercent != nil {
		t.Errorf("newest trade = %+v, want the open short", open)
	}
	if closed.Tradingsymbol != "ZZRUNTRADE" || closed.Segment != "NSE_EQ" || closed.Quantity != 9 ||
		!closed.SignalAt.Equal(entered) || !closed.EnteredAt.Equal(entered) ||
		closed.EntryPricePaise != 100050 || closed.StopPaise != 98000 ||
		closed.ExitedAt == nil || !closed.ExitedAt.Equal(entered.Add(time.Hour)) ||
		closed.ExitPricePaise == nil || *closed.ExitPricePaise != 101000 ||
		closed.ExitReason == nil || *closed.ExitReason != "stop loss" {
		t.Errorf("oldest trade = %+v, want the closed long", closed)
	}

	// 9 shares gained 950 paise each, before charges.
	if closed.PnLPaise == nil || closed.ChargesPaise == nil || closed.PnLPercent == nil {
		t.Fatalf("closed trade = %+v, want charges and a P&L", closed)
	}
	pnl, charges := *closed.PnLPaise, *closed.ChargesPaise
	if charges <= 0 || pnl != 9*950-charges {
		t.Errorf("P&L %d and charges %d, want them to add up to %d", pnl, charges, 9*950)
	}
	if want := (totalsResponse{ClosedTrades: 1, OpenTrades: 1, PnLPaise: pnl, ChargesPaise: charges}); totals != want {
		t.Errorf("totals = %+v, want %+v", totals, want)
	}

	if none, _ := list(999999999999); len(none) != 0 {
		t.Errorf("a missing run has trades: %+v", none)
	}
}
