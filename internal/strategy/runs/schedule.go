package runs

import (
	"context"
	"fmt"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/scheduler"
)

const (
	startRunsJob = "strategy-runs"
	// startRunsInterval is how long a new run waits at most before it starts.
	startRunsInterval = 15 * time.Second
)

// Schedule starts the active strategy runs that manager is not running yet,
// every startRunsInterval.
func Schedule(sched *scheduler.Scheduler, queries *db.Queries, manager *Manager) error {
	return sched.Every(startRunsJob, startRunsInterval, func(ctx context.Context) error {
		rows, err := queries.ListActiveStrategyRuns(ctx)
		if err != nil {
			return fmt.Errorf("list active strategy runs: %w", err)
		}
		for _, row := range rows {
			manager.Start(row)
		}
		return nil
	})
}
