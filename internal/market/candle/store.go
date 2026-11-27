package candle

import (
	"context"
	"fmt"

	"github.com/accruett/trading/internal/db"
)

func save(ctx context.Context, q *db.Queries, m Message) error {
	err := q.UpsertCandle(ctx, db.UpsertCandleParams{
		InstrumentToken: int64(m.Token),
		Timeframe:       m.TimeFrame.String(),
		StartAt:         m.StartAt,
		OpenPaise:       m.OpenPaise,
		HighPaise:       m.HighPaise,
		LowPaise:        m.LowPaise,
		ClosePaise:      m.ClosePaise,
		Volume:          m.Volume,
	})

	if err != nil {
		return fmt.Errorf("upsert candle: %w", err)
	}

	return nil
}
