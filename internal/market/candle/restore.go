package candle

import (
	"context"
	"fmt"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
)

// Restore loads the current session's stored candles whose bucket has not
// closed yet as the forming candles, so ticks after a marketd restart extend
// them instead of overwriting their rows with candles that start from scratch.
// Call it after SetSession and before the first tick.
func (b *Builder) Restore(ctx context.Context, q *db.Queries, now time.Time) error {
	b.mu.Lock()
	s := b.session
	b.mu.Unlock()

	// from 00:00 IST, not the open: the session's 1d candle starts there
	rows, err := q.ListSessionCandles(ctx, db.ListSessionCandlesParams{OpenAt: calendar.DayStart(s.OpenAt), CloseAt: s.CloseAt})
	if err != nil {
		return fmt.Errorf("list session candles: %w", err)
	}

	return b.seed(rows, now)
}

// seed makes every row whose bucket is still open at now a forming candle; it
// uses the same cutoff as snapshot, so a seeded candle is never one snapshot
// already closed. Each is marked changed, so the next snapshot publishes it.
func (b *Builder) seed(rows []db.Candle, now time.Time) error {
	b.mu.Lock()
	defer b.mu.Unlock()

	cutoff := now.Add(-closeGrace)
	for _, r := range rows {
		var tf TimeFrame
		if err := tf.UnmarshalText([]byte(r.Timeframe)); err != nil {
			return fmt.Errorf("candle %d %s: %w", r.InstrumentID, r.StartAt, err)
		}
		if cutoff.Compare(b.bucketEnd(r.StartAt, tf)) >= 0 { // closed: its row stays as stored
			continue
		}
		b.candles[tf][r.InstrumentID] = &forming{
			Candle: Candle{
				InstrumentID: r.InstrumentID,
				StartAt:      r.StartAt,
				OpenPaise:    r.OpenPaise,
				HighPaise:    r.HighPaise,
				LowPaise:     r.LowPaise,
				ClosePaise:   r.ClosePaise,
				Volume:       r.Volume,
			},
			changed: true,
		}
	}

	return nil
}
