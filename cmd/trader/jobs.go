package main

import (
	"context"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/system/heartbeat"
	"github.com/accruett/trading/internal/user/auth"
	"github.com/accruett/trading/internal/user/oauth"
)

// scheduleJobs registers every trader background job on sched. The caller
// starts sched afterwards and defers its Stop.
func scheduleJobs(ctx context.Context, sched *scheduler.Scheduler, queries *db.Queries) error {
	if err := heartbeat.Schedule(ctx, sched, queries, "trader"); err != nil {
		return err
	}
	if err := auth.ScheduleCleanup(sched, queries); err != nil {
		return err
	}
	if err := oauth.ScheduleCleanup(sched, queries); err != nil {
		return err
	}
	return nil
}
