package instrument

import (
	"context"
	"errors"
	"fmt"
	"log/slog"

	"github.com/accruett/trading/internal/scheduler"
)

const (
	jobName = "instruments-sync"
	// syncCron is 08:30 IST daily, after Kite publishes the day's file.
	syncCron = "30 8 * * *"
)

// errEmpty means the broker returned no instruments. Replacing the table
// with nothing would wipe it, so refresh refuses.
var errEmpty = errors.New("instruments: broker returned none")

// Schedule syncs instruments once now and then daily at syncCron. A failed
// first sync is logged, not returned: marketd still starts when the broker
// is down, and keeps yesterday's table until the next run.
func Schedule(ctx context.Context, sched *scheduler.Scheduler, store *Store, fetch Fetcher, log *slog.Logger) error {
	log = log.With("job", jobName)
	job := func(ctx context.Context) error { return refresh(ctx, fetch, store, log) }

	if err := job(ctx); err != nil {
		log.Error("initial instruments sync failed", "err", err)
	}
	return sched.Cron(jobName, syncCron, job)
}

// refresh downloads today's instruments and replaces the table with them.
func refresh(ctx context.Context, fetch Fetcher, store *Store, log *slog.Logger) error {
	list, err := fetch(ctx)
	if err != nil {
		return fmt.Errorf("fetch instruments: %w", err)
	}
	if len(list) == 0 {
		return errEmpty
	}
	if err := store.Replace(ctx, list); err != nil {
		return err // already says "replace instruments: ..."
	}
	log.Info("instruments synced", "count", len(list))
	return nil
}
