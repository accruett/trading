package auth

import (
	"context"
	"fmt"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/scheduler"
)

// ScheduleCleanup deletes expired sessions daily at 03:00 IST.
func ScheduleCleanup(sched *scheduler.Scheduler, q *db.Queries) error {
	return sched.Cron("auth-session-cleanup", "0 3 * * *", func(ctx context.Context) error {
		if _, err := q.DeleteExpiredUserSessions(ctx); err != nil {
			return fmt.Errorf("delete expired sessions: %w", err)
		}
		return nil
	})
}
