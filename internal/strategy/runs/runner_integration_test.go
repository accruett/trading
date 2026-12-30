//go:build integration

package runs

import (
	"context"
	"encoding/json"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
)

// TestManager runs a strategy run against Postgres: it beats as soon as it
// starts, starting it twice changes nothing, Stop ends it, and a run stopped
// by the user ends by itself without another beat.
func TestManager(t *testing.T) {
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
	queries := db.New(pool)

	row, err := queries.CreateStrategyRun(ctx, db.CreateStrategyRunParams{
		Strategy:            "macross",
		Mode:                modePaper,
		Params:              json.RawMessage(`{"Timeframe": "5m", "Fast": 9, "Slow": 21, "Source": 3, "Direction": "long", "StopPercent": 2}`),
		InstrumentIds:       []int64{1},
		AmountPerTradePaise: 10000000,
	})
	if err != nil {
		t.Fatalf("create run: %v", err)
	}
	t.Cleanup(func() { _, _ = pool.Exec(ctx, `DELETE FROM strategy_runs WHERE id = $1`, row.ID) })
	heartbeat := func() *time.Time {
		t.Helper()
		r, err := queries.GetStrategyRun(ctx, row.ID)
		if err != nil {
			t.Fatalf("get run: %v", err)
		}
		return r.LastHeartbeatAt
	}

	m := NewManager(queries, candle.NewCache(), slog.New(slog.DiscardHandler))
	t.Cleanup(m.Stop)
	m.Start(ActiveRun{Row: row, Strategy: &signalStrategy{}})
	m.Start(ActiveRun{Row: row, Strategy: &signalStrategy{}})
	for deadline := time.Now().Add(5 * time.Second); heartbeat() == nil; time.Sleep(10 * time.Millisecond) {
		if time.Now().After(deadline) {
			t.Fatal("no heartbeat after the start")
		}
	}
	m.mu.Lock()
	if len(m.running) != 1 {
		t.Errorf("running = %v, want only run %d", m.running, row.ID)
	}
	m.mu.Unlock()
	m.Stop()
	if len(m.running) != 0 {
		t.Errorf("running = %v after Stop, want none", m.running)
	}

	if _, err := queries.StopStrategyRun(ctx, row.ID); err != nil {
		t.Fatalf("stop run: %v", err)
	}
	last := heartbeat()
	m = NewManager(queries, candle.NewCache(), slog.New(slog.DiscardHandler))
	t.Cleanup(m.Stop)
	m.Start(ActiveRun{Row: row, Strategy: &signalStrategy{}}) // row still says active, as when the job read it just before the stop
	ended := make(chan struct{})
	go func() {
		m.wg.Wait()
		close(ended)
	}()
	select {
	case <-ended:
	case <-time.After(5 * time.Second):
		t.Fatal("a stopped run keeps going")
	}
	if got := heartbeat(); got == nil || !got.Equal(*last) {
		t.Errorf("heartbeat = %v after the stop, want %v", got, last)
	}
}
