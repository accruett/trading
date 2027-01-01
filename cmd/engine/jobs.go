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
func scheduleJobs(ctx context.Context, sched *scheduler.Scheduler, queries *db.Queries, registry *strategy.Registry, candles *candle.Cache, runManager *runs.Manager, log *slog.Logger) error {
	if err := runs.Schedule(sched, queries, registry, candles, runManager, log.With("component", "strategy-runs")); err != nil {
		return err
	}

	return heartbeat.Schedule(ctx, sched, queries, "engine")
}
