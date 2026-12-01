package main

import (
	"context"
	"log/slog"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/accruett/trading/internal/broker/zerodha"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/market/instrument"
	"github.com/accruett/trading/internal/market/ticker"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/system/heartbeat"
)

// scheduleJobs registers every marketd background job on sched. The caller
// starts sched afterwards and defers its Stop.
func scheduleJobs(ctx context.Context, sched *scheduler.Scheduler, pool *pgxpool.Pool, queries *db.Queries, tickerStatus *ticker.Status, tm *instrument.TokenMap, candleBuilder *candle.Builder, history candle.HistoryFetcher, log *slog.Logger) error {
	if err := heartbeat.Schedule(ctx, sched, queries, "marketd"); err != nil {
		return err
	}
	if err := instrument.Schedule(ctx, sched, instrument.NewStore(pool), zerodha.BrokerName, zerodha.InstrumentFetcher, tm, log); err != nil {
		return err
	}
	if err := ticker.ScheduleStatus(ctx, sched, queries, tickerStatus); err != nil {
		return err
	}
	if err := candle.ScheduleSession(sched, candleBuilder, log); err != nil {
		return err
	}
	// After the instruments sync, so the ids resolve and tm has their tokens.
	ids, err := instrumentIDs(ctx, queries, log)
	if err != nil {
		return err
	}
	if err := candle.ScheduleHistory(sched, queries, history, tm, ids, log); err != nil {
		return err
	}
	return nil
}
