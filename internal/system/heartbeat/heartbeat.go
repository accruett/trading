// Package heartbeat records that a process is alive in service_heartbeats,
// so each binary (and the UI) can see whether the other one is running.
//
// It is also the reference layout for a feature package: background job
// (this file) + HTTP routes (handler.go), using queries from internal/db.
package heartbeat

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/system/buildinfo"
)

// Interval between heartbeats. A row older than ~3×Interval means the service is down.
const Interval = 15 * time.Second

// Schedule writes a heartbeat now (failing fast if the DB is unusable) and
// then every Interval via the scheduler.
func Schedule(ctx context.Context, s *scheduler.Scheduler, queries *db.Queries, service string) error {
	instance, err := os.Hostname()
	if err != nil {
		instance = "unknown"
	}
	params := db.UpsertHeartbeatParams{
		Service:   service,
		Instance:  instance,
		Version:   buildinfo.Version,
		StartedAt: time.Now().UTC(),
	}
	beat := func(ctx context.Context) error { return queries.UpsertHeartbeat(ctx, params) }

	if err := beat(ctx); err != nil {
		return fmt.Errorf("initial heartbeat: %w", err)
	}
	return s.Every("heartbeat", Interval, beat)
}
