package ticker

import (
	"context"
	"fmt"
	"os"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/scheduler"
)

// StatusInterval is how often marketd saves the ticker status. A row older
// than ~3×StatusInterval means marketd is not running.
const StatusInterval = 15 * time.Second

// ScheduleStatus saves st to ticker_status now (failing fast if the DB is
// unusable) and then every StatusInterval via the scheduler.
func ScheduleStatus(ctx context.Context, s *scheduler.Scheduler, queries *db.Queries, st *Status) error {
	instance, err := os.Hostname()
	if err != nil {
		instance = "unknown"
	}
	save := func(ctx context.Context) error {
		return queries.UpsertTickerStatus(ctx, statusParams(instance, st.Snapshot()))
	}

	if err := save(ctx); err != nil {
		return fmt.Errorf("initial ticker status: %w", err)
	}
	return s.Every("ticker-status", StatusInterval, save)
}

// statusParams maps a snapshot to the upsert's parameters: zero times and an
// empty error become NULL.
func statusParams(instance string, snap StatusSnapshot) db.UpsertTickerStatusParams {
	return db.UpsertTickerStatusParams{
		Instance:      instance,
		Source:        snap.Source,
		State:         string(snap.State),
		Tokens:        int32(snap.Tokens), //nolint:gosec // a few thousand tokens at most
		NextConnectAt: timeOrNil(snap.NextConnectAt),
		LastError:     stringOrNil(snap.LastError),
		LastErrorAt:   timeOrNil(snap.LastErrorAt),
		LastTickAt:    timeOrNil(snap.LastTickAt),
		SessionTicks:  snap.SessionTicks,
	}
}

// timeOrNil returns nil for the zero time, else t in UTC.
func timeOrNil(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	u := t.UTC()
	return &u
}

// stringOrNil returns nil for "".
func stringOrNil(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}
