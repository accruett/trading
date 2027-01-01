//go:build integration

package runs

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/scheduler"
)

// TestSchedule: a run created after the jobs are registered starts with its
// stored candles in front of the live ones, although an older run cannot be
// built, and the cache refresh covers it too.
func TestSchedule(t *testing.T) {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	ctx := context.Background()
	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 4}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)
	queries := db.New(pool)

	// The test instrument uses an exchange token no real contract has.
	const token = 900000307
	cleanup := func() {
		_, _ = pool.Exec(ctx, `DELETE FROM strategy_runs WHERE instrument_ids && ARRAY(
			SELECT id FROM instruments WHERE exchange_token = $1)`, token)
		_, _ = pool.Exec(ctx, `DELETE FROM candles WHERE instrument_id IN
			(SELECT id FROM instruments WHERE exchange_token = $1)`, token)
		_, _ = pool.Exec(ctx, `DELETE FROM instruments WHERE exchange_token = $1`, token)
	}
	cleanup()
	t.Cleanup(cleanup)
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO instruments
		(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
		VALUES ('NSE_EQ', $1, 'ZZSCHEDULE', 'EQ', 5, 1) RETURNING id`, token).Scan(&id); err != nil {
		t.Fatalf("insert instrument: %v", err)
	}
	// Six 5m candles closing at 1 to 6, and a newer live one closing at 7.
	open := time.Date(2026, time.November, 30, 9, 15, 0, 0, config.IST)
	for i := range 6 {
		if _, err := pool.Exec(ctx, `INSERT INTO candles
			(instrument_id, timeframe, start_at, open_paise, high_paise, low_paise, close_paise, volume)
			VALUES ($1, '5m', $2, 1, 9, 1, $3, 5)`, id, open.Add(time.Duration(i)*5*time.Minute), i+1); err != nil {
			t.Fatalf("insert candle: %v", err)
		}
	}
	cache := candle.NewCache()
	cache.Set(candle.Message{TimeFrame: candle.TF5m, Candle: candle.Candle{
		InstrumentID: id, StartAt: open.Add(30 * time.Minute), ClosePaise: 7}})

	log := slog.New(slog.DiscardHandler)
	m := NewManager(queries, cache, log)
	t.Cleanup(m.Stop)
	// Leave the runs already in the database alone: the job skips running ones.
	existing, err := queries.ListActiveStrategyRuns(ctx)
	if err != nil {
		t.Fatalf("list runs: %v", err)
	}
	for _, row := range existing {
		m.running[row.ID] = true
	}

	sched, err := scheduler.New(log)
	if err != nil {
		t.Fatalf("scheduler: %v", err)
	}
	t.Cleanup(sched.Stop)
	if err := Schedule(sched, queries, newRegistry(t), cache, m, log); err != nil {
		t.Fatalf("Schedule: %v", err)
	}
	sched.Start()

	create := func(strategyName string) int64 {
		t.Helper()
		row, err := queries.CreateStrategyRun(ctx, db.CreateStrategyRunParams{
			Strategy:            strategyName,
			Mode:                modePaper,
			Params:              json.RawMessage(`{"Timeframe": "5m", "Fast": 1, "Slow": 2, "Source": 3, "Direction": "long", "StopPercent": 2}`),
			InstrumentIds:       []int64{id},
			AmountPerTradePaise: 10000000,
		})
		if err != nil {
			t.Fatalf("create run: %v", err)
		}
		return row.ID
	}
	create("missing")
	runID := create("macross")

	// runJob runs the job once and waits for the newest cached closes to be want.
	// Older ones may come before them, if another active run needs more candles.
	runJob := func(name string, want []int64) {
		t.Helper()
		if err := sched.RunNow(name); err != nil {
			t.Fatalf("RunNow(%s): %v", name, err)
		}
		var got []int64
		for deadline := time.Now().Add(5 * time.Second); time.Now().Before(deadline); time.Sleep(10 * time.Millisecond) {
			got = nil
			for _, c := range cache.Last(candle.TF5m, id, len(want)) {
				got = append(got, c.ClosePaise)
			}
			if slices.Equal(got, want) {
				return
			}
		}
		t.Fatalf("closes after %s = %v, want %v", name, got, want)
	}

	// macross with Slow 2 needs 4 candles, and CandlesNeeded adds one.
	runJob(startRunsJob, []int64{2, 3, 4, 5, 6, 7})
	for deadline := time.Now().Add(5 * time.Second); !m.isRunning(runID); time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("the new run did not start")
		}
	}
	// The refresh leaves only stored candles.
	runJob(cacheRefreshJob, []int64{2, 3, 4, 5, 6})
}
