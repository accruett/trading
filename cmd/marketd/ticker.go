package main

import (
	"context"
	"fmt"
	"log/slog"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/broker/session"
	"github.com/accruett/trading/internal/broker/zerodha"
	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/instrument"
	"github.com/accruett/trading/internal/market/ticker"
)

// tickerInstruments are the instruments the ticker subscribes to, as
// "<segment>:<tradingsymbol>": a fixed set of large-cap stocks and indices
// for testing the tick pipeline. Placeholder until strategies choose their
// instruments. Symbols, not ids: ids differ between databases.
var tickerInstruments = []string{
	"NSE_EQ:RELIANCE",
	"NSE_EQ:TCS",
	"NSE_EQ:INFY",
	"NSE_EQ:HDFCBANK",
	"NSE_EQ:SBIN",
	"NSE_INDEX:NIFTY 50", // index: no volume
	"NSE_INDEX:NIFTY IT", // index: no volume
}

// newTicker builds the Kite ticker for the market-data account chosen in the
// UI; onTick gets every tick in process (the candle builder) before it is
// published. With no account chosen the ticker keeps retrying and its status
// says why.
func newTicker(cfg config.Marketd, pool *pgxpool.Pool, nc *nats.Conn, tm *instrument.TokenMap, onTick func(ticker.Tick), log *slog.Logger) (status *ticker.Status, run func(ctx context.Context)) {
	tickerLog := log.With("component", "ticker")
	key := cfg.SecretsKey.Key()
	queries := db.New(pool)
	stream := zerodha.Ticker(
		account.NewStore(pool, key),
		session.NewStore(queries, key),
		tickerLog,
	)
	status = ticker.NewStatus(len(tickerInstruments))
	return status, func(ctx context.Context) {
		// Resolved once, after the first instruments sync (the ticker starts
		// after scheduleJobs). Missing ones need a restart to be picked up.
		ids, err := instrumentIDs(ctx, queries, tickerLog)
		if err != nil {
			tickerLog.Error("ticker: not started", "err", err)
			return
		}
		ticker.Run(ctx, stream, ids, tm, nc, status, time.Minute, onTick, tickerLog)
	}
}

// instrumentIDs resolves tickerInstruments to instrument ids, warning about
// any not found. The ticker and the candle history sync both use it.
func instrumentIDs(ctx context.Context, queries *db.Queries, log *slog.Logger) ([]int64, error) {
	ids, err := queries.InstrumentIDsByKey(ctx, db.InstrumentIDsByKeyParams{
		Broker: zerodha.BrokerName,
		Keys:   tickerInstruments,
	})
	if err != nil {
		return nil, fmt.Errorf("resolve instruments: %w", err)
	}
	if len(ids) != len(tickerInstruments) {
		log.Warn("some instruments not found", "found", len(ids), "want", len(tickerInstruments))
	}
	return ids, nil
}

// startTicker runs run in a goroutine and returns a stop func that cancels it
// and waits. Its own cancel also stops the ticker when serve returns early.
func startTicker(ctx context.Context, run func(ctx context.Context)) (stop func()) {
	tickerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(tickerCtx)
	}()
	return func() {
		cancel()
		<-done
	}
}
