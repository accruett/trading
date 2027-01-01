//go:build integration

package runs

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"os"
	"strings"
	"testing"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
)

// TestLoadActive: active runs come back built and oldest first, stopped ones
// are left out, and one that cannot be built is logged and left out. It works in a
// transaction that is rolled back, so the runs already in the database are
// neither used nor changed.
func TestLoadActive(t *testing.T) {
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
	tx, err := pool.Begin(ctx)
	if err != nil {
		t.Fatalf("Begin: %v", err)
	}
	t.Cleanup(func() { _ = tx.Rollback(ctx) })
	if _, err := tx.Exec(ctx, `DELETE FROM strategy_run_trades`); err != nil {
		t.Fatalf("hide the existing trades: %v", err)
	}
	if _, err := tx.Exec(ctx, `DELETE FROM strategy_runs`); err != nil {
		t.Fatalf("hide the existing runs: %v", err)
	}

	queries := db.New(tx)
	create := func(strategyName string) int64 {
		t.Helper()
		row, err := queries.CreateStrategyRun(ctx, db.CreateStrategyRunParams{
			Strategy:            strategyName,
			Mode:                modePaper,
			Params:              json.RawMessage(`{"Timeframe": "5m", "Fast": 9, "Slow": 21, "Source": 3, "Direction": "long", "StopPercent": 2}`),
			InstrumentIds:       []int64{1},
			AmountPerTradePaise: 10000000,
		})
		if err != nil {
			t.Fatalf("create run: %v", err)
		}
		return row.ID
	}
	stop := func(id int64) {
		t.Helper()
		if n, err := queries.StopStrategyRun(ctx, id); err != nil || n != 1 {
			t.Fatalf("stop run %d: %d rows, %v", id, n, err)
		}
	}
	first, stopped, last := create("macross"), create("macross"), create("macross")
	stop(stopped)

	var logged bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	checkLoaded := func() {
		t.Helper()
		got, err := LoadActive(ctx, queries, newRegistry(t), candle.NewCache(), log)
		if err != nil {
			t.Fatalf("LoadActive() error = %v", err)
		}
		if len(got) != 2 || got[0].Row.ID != first || got[1].Row.ID != last {
			t.Fatalf("LoadActive() = %+v, want runs %d and %d", got, first, last)
		}
		for _, r := range got {
			if r.Strategy == nil {
				t.Errorf("run %d has no strategy", r.Row.ID)
			}
		}
	}
	checkLoaded()
	if logged.Len() > 0 {
		t.Errorf("logged %q, want nothing", &logged)
	}

	unknown := create("missing")
	checkLoaded()
	if want := fmt.Sprintf("run_id=%d ", unknown); !strings.Contains(logged.String(), want) {
		t.Errorf("logged %q, want an error with %s", &logged, want)
	}
}
