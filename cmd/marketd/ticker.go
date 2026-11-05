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

// newTicker picks the tick source from config: live from the Kite websocket
// for one user's Kite session, connected only during trading sessions
// (market/calendar), or made up around the clock in dev
// (MARKETD_TICKER_SOURCE=sim). Ticks are published on NATS
// (market.v1.tick.<token>). run is nil when the ticker is disabled; the
// status is always valid, so its job can be scheduled either way.
func newTicker(cfg config.Marketd, queries *db.Queries, nc *nats.Conn, log *slog.Logger) (status *ticker.Status, run func(ctx context.Context)) {
	tickerLog := log.With("component", "ticker")
	switch {
	case cfg.TickerSource == config.TickerSim:
		tickerLog.Warn("ticker source is SIMULATED: made-up prices, not market data")
		if cfg.TickerUserID != 0 {
			tickerLog.Warn("MARKETD_TICKER_USER_ID is ignored with MARKETD_TICKER_SOURCE=sim", "user_id", cfg.TickerUserID)
		}
		stream := ticker.Simulated(time.Second)
		status = ticker.NewStatus("sim", len(tickerTokens))
		return status, func(ctx context.Context) {
			ticker.RunAlways(ctx, stream, tickerTokens, nc, status, time.Minute, tickerLog)
		}
	case cfg.TickerUserID != 0:
		key := cfg.SecretsKey.Key()
		stream := zerodha.Ticker(
			account.NewStore(queries, key),
			session.NewStore(queries, key),
			cfg.TickerUserID,
			tickerLog,
		)
		status = ticker.NewStatus("kite", len(tickerTokens))
		return status, func(ctx context.Context) {
			ticker.Run(ctx, stream, tickerTokens, nc, status, time.Minute, tickerLog)
		}
	default:
		log.Info("ticker disabled: MARKETD_TICKER_USER_ID not set")
		return ticker.NewStatus("off", len(tickerTokens)), nil
	}
}

// startTicker runs the ticker in its own goroutine (the run loop blocks) and
// returns a stop func that cancels it and waits for it to finish. It has its
// own cancel, so the ticker also stops when serve returns early (e.g. the
// health server fails to bind), not only on a signal. A nil run is a no-op.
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
