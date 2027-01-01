package runs

import (
	"context"
	"log/slog"
	"sync"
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

	cacheRefreshJob = "candle-cache-refresh"
	// cacheRefreshCron is 08:00 IST daily, before any session's pre-open.
	cacheRefreshCron = "0 8 * * *"
)

// Schedule registers the two jobs that keep cache filled for the active runs.
// One starts the runs that manager is not running yet, every startRunsInterval,
// after adding their stored candles to cache. The other refreshes cache daily
// at cacheRefreshCron, as the history sync has corrected the last session since.
func Schedule(sched *scheduler.Scheduler, queries *db.Queries, registry *strategy.Registry, cache *candle.Cache, manager *Manager, log *slog.Logger) error {
	// One job at a time: a refresh that listed the runs before a new one was
	// created would drop the candles just added for it.
	var mu sync.Mutex

	err := sched.Every(startRunsJob, startRunsInterval, func(ctx context.Context) error {
		mu.Lock()
		defer mu.Unlock()

		active, err := LoadActive(ctx, queries, registry, cache, log)
		if err != nil {
			return err
		}
		for _, r := range active {
			if manager.isRunning(r.Row.ID) {
				continue
			}
			counts, instrumentIDs := CandlesNeeded([]ActiveRun{r})
			if err := cache.WarmUp(ctx, queries, counts, instrumentIDs, time.Now()); err != nil {
				// The next time the job runs, it tries again.
				log.Error("load stored candles failed", "run_id", r.Row.ID, "err", err)
				continue
			}
			manager.Start(r)
		}
		return nil
	})
	if err != nil {
		return err
	}

	return sched.Cron(cacheRefreshJob, cacheRefreshCron, func(ctx context.Context) error {
		mu.Lock()
		defer mu.Unlock()

		active, err := LoadActive(ctx, queries, registry, cache, log)
		if err != nil {
			return err
		}
		counts, instrumentIDs := CandlesNeeded(active)
		if err := cache.Refresh(ctx, queries, counts, instrumentIDs, time.Now()); err != nil {
			return err
		}
		log.Info("candle cache refreshed", "runs", len(active), "instruments", len(instrumentIDs))
		return nil
	})
}
