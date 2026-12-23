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
	// After the instruments sync, so tm has the universe's tokens.
	if err := candle.ScheduleHistory(sched, queries, history, tm, queries.UniverseHistory, log); err != nil {
		return err
	}
	return nil
}
