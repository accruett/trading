// Command marketd owns market data.
//
//	marketd           start the service
//	marketd version   print build info
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/broker/session"
	"github.com/accruett/trading/internal/broker/zerodha"
	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/httpserver"
	"github.com/accruett/trading/internal/logger"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/market/instrument"
	"github.com/accruett/trading/internal/messaging"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/system/buildinfo"
	"github.com/accruett/trading/internal/system/jobs"
	"github.com/accruett/trading/internal/system/logs"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	if len(os.Args) > 1 && os.Args[1] == "version" {
		fmt.Printf("marketd %s (commit %s, built %s)\n", buildinfo.Version, buildinfo.Commit, buildinfo.BuildTime)
		return nil
	}

	cfg, err := config.LoadMarketd()
	if err != nil {
		return err
	}
	logPublisher := logs.NewPublisher("marketd")
	log, err := logger.New(cfg.Log, "marketd", buildinfo.Version, logPublisher)
	if err != nil {
		return err
	}

	// ctx is cancelled on Ctrl+C or SIGTERM (systemctl stop).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return serve(ctx, cfg, log, logPublisher)
}

// serve starts every component in dependency order and blocks until shutdown.
// Each cleanup is deferred right after its start; defers run in reverse order.
func serve(ctx context.Context, cfg config.Marketd, log *slog.Logger, logPublisher *logs.Publisher) error {
	// 1. Postgres. The schema is owned by trader; marketd only checks it is current.
	pool, err := db.Connect(ctx, cfg.DB, "marketd")
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.CheckSchema(ctx, cfg.DB.URL); err != nil {
		return err
	}
	queries := db.New(pool)

	// 2. NATS: hosted by natsd; marketd is a client.
	nc, err := messaging.Connect("marketd", cfg.NATSURL, log)
	if err != nil {
		return err
	}
	defer messaging.Close(nc)
	// Log records go to NATS too (LOGS stream); stop runs before Close drains.
	stopLogs := logPublisher.Attach(nc)
	defer stopLogs()

	js, err := jetstream.New(nc)
	if err != nil {
		return fmt.Errorf("jetstream: %w", err)
	}
	if err := logs.CreateOrUpdateStream(ctx, js); err != nil {
		return err
	}
	if err := candle.CreateOrUpdateSnapshotStream(ctx, js); err != nil {
		return err
	}

	// Fed in process by the ticker (step 3), not from NATS. Its session is
	// set by the candle-session job (step 4), before the ticker starts.
	candleBuilder := candle.NewBuilder()
	// Publishes the builder's candles every 100 ms and writes them to Postgres
	// every second. Its stop is deferred before the ticker's, so it runs after
	// the ticker stops: the final flush sees the last ticks, and the pool and
	// NATS are still open.
	stopSnapshotter := startSnapshotter(ctx, candleBuilder, queries, nc, log.With("component", "candle-snapshotter"))
	defer stopSnapshotter()

	tm := instrument.NewTokenMap(queries, zerodha.BrokerName)

	// 3. Ticker source (ticker.go). Built here because the step 4 job saves
	// its status; started in step 5, once setup can no longer fail.
	tickerStatus, runTicker := newTicker(cfg, pool, nc, tm, candleBuilder.BuildFromTick, log)

	// 4. Background jobs (jobs.go).
	sched, err := scheduler.New(log)
	if err != nil {
		return err
	}
	defer sched.Stop()
	key := cfg.SecretsKey.Key()
	history := zerodha.History(account.NewStore(pool, key), session.NewStore(queries, key))
	if err := scheduleJobs(ctx, sched, pool, queries, tickerStatus, tm, candleBuilder, history, log); err != nil {
		return err
	}
	sched.Start()
	// Answer the jobs page: list jobs and run one on request.
	if err := jobs.Serve(nc, "marketd", sched, log); err != nil {
		return err
	}

	// Carry on the candles a previous marketd was forming. Needs the session
	// (set by step 4) and must run before the first tick (step 5); a failure
	// stops the boot, since an empty builder would overwrite the stored rows.
	if err := candleBuilder.Restore(ctx, queries, time.Now()); err != nil {
		return err
	}

	// 5. Start the ticker last, so a failed boot never connects to Kite. Its
	// stop is deferred after messaging.Close(nc), so it runs first: the
	// ticker stops publishing before NATS drains.
	stopTicker := startTicker(ctx, runTicker, tickerStopTimeout, log)
	defer stopTicker()

	// 6. HTTP: health endpoints only (no UI, no API).
	router := httpserver.New(log, cfg.IsProd(), nil,
		httpserver.PostgresCheck(pool), httpserver.NATSCheck(nc))

	log.Info("marketd starting", "health_addr", cfg.HealthAddr)
	err = httpserver.Run(ctx, cfg.HealthAddr, router) // blocks until shutdown
	log.Info("shutting down")
	return err
}

// startSnapshotter runs candle.RunSnapshotter in a goroutine and returns a stop
// func that cancels it and waits for its final flush. Its context ignores
// shutdown on purpose: only stop ends it, so the order of the deferred stops
// decides when the final flush runs.
func startSnapshotter(ctx context.Context, b *candle.Builder, q *db.Queries, nc *nats.Conn, log *slog.Logger) (stop func()) {
	snapCtx, cancel := context.WithCancel(context.WithoutCancel(ctx))
	done := make(chan struct{})
	go func() {
		defer close(done)
		candle.RunSnapshotter(snapCtx, b, q, nc, log)
	}()
	return func() {
		cancel()
		<-done
	}
}
