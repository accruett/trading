package runs

import (
	"context"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/strategy"
)

const (
	startRunsJob = "strategy-runs"
	// startRunsInterval is how long a new run waits at most before it starts.
	startRunsInterval = 15 * time.Second
)

// Schedule starts the active strategy runs that manager is not running yet,
// every startRunsInterval. It builds their strategies as LoadActive does.
func Schedule(sched *scheduler.Scheduler, queries *db.Queries, registry *strategy.Registry, cache *candle.Cache, manager *Manager) error {
	return sched.Every(startRunsJob, startRunsInterval, func(ctx context.Context) error {
		active, err := LoadActive(ctx, queries, registry, cache)
		if err != nil {
			return err
		}
		for _, r := range active {
			manager.Start(r)
		}
		return nil
	})
}
