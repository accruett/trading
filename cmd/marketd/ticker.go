package main

import (
	"context"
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

// newTicker builds the Kite ticker for the market-data account chosen in the
// UI, streaming the universe (read again at every connect); onTick gets every
// tick in process (the candle builder) before it is published. With no
// account chosen or an empty universe the ticker keeps retrying and its
// status says why.
func newTicker(cfg config.Marketd, pool *pgxpool.Pool, nc *nats.Conn, tm *instrument.TokenMap, onTick func(ticker.Tick), log *slog.Logger) (status *ticker.Status, run func(ctx context.Context)) {
	tickerLog := log.With("component", "ticker")
	key := cfg.SecretsKey.Key()
	queries := db.New(pool)
	stream := zerodha.Ticker(
		account.NewStore(pool, key),
		session.NewStore(queries, key),
		tickerLog,
	)
	status = ticker.NewStatus()
	return status, func(ctx context.Context) {
		ticker.Run(ctx, stream, queries.UniverseIDs, tm, nc, status, time.Minute, onTick, tickerLog)
	}
}

// tickerStopTimeout bounds how long shutdown waits for the ticker. It is
// only slow while Kite's library sleeps between reconnects (up to 60s, past
// systemd's TimeoutStopSec); the websocket is down then, so no tick can
// arrive after the snapshotter's final save.
const tickerStopTimeout = 5 * time.Second

// startTicker runs run in a goroutine and returns a stop func that cancels it
// and waits up to timeout; after that it logs and returns, leaving the
// goroutine to end with the process. Its own cancel also stops the ticker
// when serve returns early.
func startTicker(ctx context.Context, run func(ctx context.Context), timeout time.Duration, log *slog.Logger) (stop func()) {
	tickerCtx, cancel := context.WithCancel(ctx)
	done := make(chan struct{})
	go func() {
		defer close(done)
		run(tickerCtx)
	}()
	return func() {
		cancel()
		select {
		case <-done:
		case <-time.After(timeout):
			log.Warn("ticker did not stop in time, shutting down without it (Kite reconnect backoff)",
				"waited", timeout)
		}
	}
}
