package runs

import (
	"context"
	"fmt"
	"log/slog"
	"slices"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// ActiveRun is a strategy run that is not stopped, with its strategy built.
type ActiveRun struct {
	Row      db.StrategyRun
	Strategy strategy.Strategy
	// trades are the open ones and those closed today, oldest first. The run's
	// own goroutine loads them and keeps them current.
	trades []db.StrategyRunTrade
	// stale means trades may differ from the saved ones, as after a failed
	// write: they must be loaded again before the run trades on.
	stale bool
}

// LoadActive returns the active runs, oldest first, their strategies reading
// candles from cache. A run that cannot be built is logged and left out.
func LoadActive(ctx context.Context, queries *db.Queries, registry *strategy.Registry, cache *candle.Cache, log *slog.Logger) ([]ActiveRun, error) {
	rows, err := queries.ListActiveStrategyRuns(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active strategy runs: %w", err)
	}

	active := make([]ActiveRun, 0, len(rows))
	for _, row := range rows {
		s, err := registry.BuildStrategy(row.Strategy, row.Params, row.InstrumentIds, cache)
		if err != nil {
			log.Error("strategy run cannot be built", "run_id", row.ID, "strategy", row.Strategy, "err", err)
			continue
		}
		active = append(active, ActiveRun{Row: row, Strategy: s})
	}
	return active, nil
}

// CandlesNeeded returns what to warm up the shared cache with so that every
// active run can give signals from the start: the most candles any of them
// needs per timeframe, and the instruments of all of them, each once.
func CandlesNeeded(active []ActiveRun) (counts map[candle.TimeFrame]int, instrumentIDs []int64) {
	counts = make(map[candle.TimeFrame]int)
	for _, r := range active {
		for tf, n := range r.Strategy.GetBackdatedCandleCount() {
			// One more: the newest stored candle may still be forming.
			counts[tf] = max(counts[tf], n+1)
		}
		instrumentIDs = append(instrumentIDs, r.Row.InstrumentIds...)
	}

	slices.Sort(instrumentIDs)
	return counts, slices.Compact(instrumentIDs)
}
