package runs

import (
	"context"
	"fmt"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// ActiveRun is a strategy run that is not stopped, with its strategy built.
type ActiveRun struct {
	Row      db.StrategyRun
	Strategy strategy.Strategy
}

// LoadActive returns every active run, oldest first, its strategy reading
// candles from cache. One run that cannot be built fails them all.
func LoadActive(ctx context.Context, queries *db.Queries, registry *strategy.Registry, cache *candle.Cache) ([]ActiveRun, error) {
	rows, err := queries.ListActiveStrategyRuns(ctx)
	if err != nil {
		return nil, fmt.Errorf("list active strategy runs: %w", err)
	}

	active := make([]ActiveRun, 0, len(rows))
	for _, row := range rows {
		s, err := registry.BuildStrategy(row.Strategy, row.Params, row.InstrumentIds, cache)
		if err != nil {
			return nil, fmt.Errorf("strategy run %d: %w", row.ID, err)
		}
		active = append(active, ActiveRun{Row: row, Strategy: s})
	}
	return active, nil
}
