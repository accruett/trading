package candle

import (
	"context"
	"fmt"

	"github.com/accruett/trading/internal/db"
)

// upsertAll writes messages in one batch round trip; it returns the first failure.
func upsertAll(ctx context.Context, q *db.Queries, messages []Message) error {
	params := make([]db.UpsertCandlesParams, len(messages))
	for i, m := range messages {
		params[i] = db.UpsertCandlesParams{
			InstrumentID: m.InstrumentID,
			Timeframe:    m.TimeFrame.String(),
			StartAt:      m.StartAt,
			OpenPaise:    m.OpenPaise,
			HighPaise:    m.HighPaise,
			LowPaise:     m.LowPaise,
			ClosePaise:   m.ClosePaise,
			Volume:       m.Volume,
		}
	}

	var firstErr error
	results := q.UpsertCandles(ctx, params)
	results.Exec(func(i int, err error) {
		if err != nil && firstErr == nil {
			m := messages[i]
			firstErr = fmt.Errorf("upsert candle %d %s %s: %w", m.InstrumentID, m.TimeFrame, m.StartAt, err)
		}
	})
	if err := results.Close(); err != nil && firstErr == nil {
		firstErr = fmt.Errorf("upsert candles: %w", err)
	}

	return firstErr
}
