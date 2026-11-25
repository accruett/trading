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
	"github.com/accruett/trading/internal/market/ticker"
)

// tickerTokens are the Kite instrument tokens the ticker subscribes to: a
// fixed set of large-cap stocks and indices for testing the tick pipeline.
// Placeholder until strategies choose their instruments.
var tickerTokens = []uint32{
	738561,  // NSE:RELIANCE
	2953217, // NSE:TCS
	408065,  // NSE:INFY
	341249,  // NSE:HDFCBANK
	779521,  // NSE:SBIN
	256265,  // NSE:NIFTY 50 (index: no volume)
	259849,  // NSE:NIFTY IT (index: no volume)
}

// newTicker builds the Kite ticker for cfg.TickerUserID. run is nil when the
// ticker is disabled; status is always valid, so its job is scheduled either way.
func newTicker(cfg config.Marketd, queries *db.Queries, nc *nats.Conn, log *slog.Logger) (status *ticker.Status, run func(ctx context.Context)) {
	if cfg.TickerUserID == 0 {
		log.Info("ticker disabled: MARKETD_TICKER_USER_ID not set")
		return ticker.NewStatus(len(tickerTokens)), nil
	}
	tickerLog := log.With("component", "ticker")
	key := cfg.SecretsKey.Key()
	stream := zerodha.Ticker(
		account.NewStore(queries, key),
		session.NewStore(queries, key),
		cfg.TickerUserID,
		tickerLog,
	)
	status = ticker.NewStatus(len(tickerTokens))
	return status, func(ctx context.Context) {
		ticker.Run(ctx, stream, tickerTokens, nc, status, time.Minute, tickerLog)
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
