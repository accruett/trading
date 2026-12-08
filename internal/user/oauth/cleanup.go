package oauth

import (
	"context"
	"fmt"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/scheduler"
)

// ScheduleCleanup deletes expired codes and tokens daily at 03:00 IST.
func ScheduleCleanup(sched *scheduler.Scheduler, q *db.Queries) error {
	return sched.Cron("oauth-cleanup", "0 3 * * *", func(ctx context.Context) error {
		if err := q.DeleteExpiredOAuth(ctx); err != nil {
			return fmt.Errorf("delete expired oauth codes and tokens: %w", err)
		}
		return nil
	})
}
