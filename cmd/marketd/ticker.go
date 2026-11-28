package main

import (
	"context"
	"log/slog"
	"time"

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

// newTicker builds the Kite ticker for cfg.TickerUserID; onTick gets every
// tick in process (the candle builder) before it is published. run is nil when the
// ticker is disabled; status is always valid, so its job is scheduled either way.
func newTicker(cfg config.Marketd, queries *db.Queries, nc *nats.Conn, tm *instrument.TokenMap, onTick func(ticker.Tick), log *slog.Logger) (status *ticker.Status, run func(ctx context.Context)) {
	if cfg.TickerUserID == 0 {
		log.Info("ticker disabled: MARKETD_TICKER_USER_ID not set")
		return ticker.NewStatus(len(tickerInstruments)), nil
	}
	tickerLog := log.With("component", "ticker")
	key := cfg.SecretsKey.Key()
	stream := zerodha.Ticker(
		account.NewStore(queries, key),
		session.NewStore(queries, key),
		cfg.TickerUserID,
		tickerLog,
	)
	status = ticker.NewStatus(len(tickerInstruments))
	return status, func(ctx context.Context) {
		// Resolved once, after the first instruments sync (the ticker starts
		// after scheduleJobs). Missing ones need a restart to be picked up.
		ids, err := queries.InstrumentIDsByKey(ctx, db.InstrumentIDsByKeyParams{
			Broker: zerodha.BrokerName,
			Keys:   tickerInstruments,
		})
		if err != nil {
			tickerLog.Error("ticker: resolve instruments, not started", "err", err)
			return
		}
		if len(ids) != len(tickerInstruments) {
			tickerLog.Warn("ticker: some instruments not found",
				"found", len(ids), "want", len(tickerInstruments))
		}
		ticker.Run(ctx, stream, ids, tm, nc, status, time.Minute, onTick, tickerLog)
	}
}

// startTicker runs run in a goroutine and returns a stop func that cancels it
// and waits. Its own cancel also stops the ticker when serve returns early.
// A nil run is a no-op.
func startTicker(ctx context.Context, run func(ctx context.Context)) (stop func()) {
	if run == nil {
		return func() {}
	}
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
