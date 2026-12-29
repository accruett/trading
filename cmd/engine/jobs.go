package main

import (
	"context"
	"log/slog"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/strategy"
	"github.com/accruett/trading/internal/strategy/runs"
	"github.com/accruett/trading/internal/system/heartbeat"
)

// scheduleJobs registers every engine background job on sched. The caller
// starts sched afterwards and defers its Stop.
func scheduleJobs(ctx context.Context, sched *scheduler.Scheduler, queries *db.Queries, registry *strategy.Registry, candles *candle.Cache, tfCandleCounts map[candle.TimeFrame]int, instrumentIDs []int64, runManager *runs.Manager, log *slog.Logger) error {
	if err := candle.ScheduleCacheRefresh(sched, candles, queries, tfCandleCounts, instrumentIDs, log); err != nil {
		return err
	}

	if err := runs.Schedule(sched, queries, registry, candles, runManager); err != nil {
		return err
	}

	return heartbeat.Schedule(ctx, sched, queries, "engine")
}
