package candle

import (
	"context"
	"log/slog"
	"time"

	"github.com/accruett/trading/internal/db"
)

// RunSnapshotter upserts the builder's closed and forming candles into the candles
// table every second until ctx is done, then flushes once more.
func RunSnapshotter(ctx context.Context, b *Builder, q *db.Queries, log *slog.Logger) {
	t := time.NewTicker(time.Second)
	defer t.Stop()

	for {
		select {
		case <-ctx.Done():
			// Final flush on shutdown; ctx is already cancelled, so use a fresh short one.
			fctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), time.Second*5)
			flush(fctx, b, q, time.Now(), log)
			cancel()
			return
		case now := <-t.C:
			flush(ctx, b, q, now, log)
		}
	}
}

func flush(ctx context.Context, b *Builder, q *db.Queries, now time.Time, log *slog.Logger) {
	s := b.snapshot(now) // builder closes due candles, hands out closed + forming
	messages := append(s.closedCandles, s.formingCandles...)
	if len(messages) == 0 {
		return
	}

	if err := upsertAll(ctx, q, messages); err != nil {
		log.Error("candle flush", "messages", len(messages), "err", err)
		b.requeueClosed(s.closedCandles) // forming candles are re-read next snapshot
	}
}
