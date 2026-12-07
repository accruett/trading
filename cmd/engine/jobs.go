package main

import (
	"context"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/system/heartbeat"
)

// scheduleJobs registers every engine background job on sched. The caller
// starts sched afterwards and defers its Stop.
func scheduleJobs(ctx context.Context, sched *scheduler.Scheduler, queries *db.Queries) error {
	return heartbeat.Schedule(ctx, sched, queries, "engine")
}
