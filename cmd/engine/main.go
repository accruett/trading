// Command engine will run strategies, orders, risk and reconciliation.
//
//	engine           start the service
//	engine version   print build info
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/httpserver"
	"github.com/accruett/trading/internal/logger"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/messaging"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/strategy/catalog"
	"github.com/accruett/trading/internal/strategy/runs"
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
		fmt.Printf("engine %s (commit %s, built %s)\n", buildinfo.Version, buildinfo.Commit, buildinfo.BuildTime)
		return nil
	}

	cfg, err := config.LoadEngine()
	if err != nil {
		return err
	}
	logPublisher := logs.NewPublisher("engine")
	log, err := logger.New(cfg.Log, "engine", buildinfo.Version, logPublisher)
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
func serve(ctx context.Context, cfg config.Engine, log *slog.Logger, logPublisher *logs.Publisher) error {
	// 1. Postgres. The schema is owned by trader; engine only checks it is current.
	pool, err := db.Connect(ctx, cfg.DB, "engine")
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.CheckSchema(ctx, cfg.DB.URL); err != nil {
		return err
	}
	queries := db.New(pool)

	// 2. NATS: hosted by natsd; engine is a client.
	nc, err := messaging.Connect("engine", cfg.NATSURL, log)
	if err != nil {
		return err
	}
	defer messaging.Close(nc)
	// Log records go to NATS too (LOGS stream); stop runs before Close drains.
	stopLogs := logPublisher.Attach(nc)
	defer stopLogs()

	// 3. Strategies: build every active run on one shared candle cache. Engine
	// refuses to start if one cannot be built; stop that run in the UI.
	candlesCache := candle.NewCache()
	strategyRegistry, err := catalog.NewRegistry()
	if err != nil {
		return err
	}
	log.Info("strategies registered", "names", strategyRegistry.Names())
	activeRuns, err := runs.LoadActive(ctx, queries, strategyRegistry, candlesCache)
	if err != nil {
		return err
	}
	for _, r := range activeRuns {
		log.Info("strategy run loaded", "run_id", r.Row.ID, "strategy", r.Row.Strategy,
			"mode", r.Row.Mode, "instruments", len(r.Row.InstrumentIds))
	}

	// 4. Candles: first the stored ones the runs need, as the cache ignores
	// candles older than its newest. Then the latest from marketd's SNAPSHOT
	// stream and every update; fails if the stream does not exist (marketd
	// never ran).
	tfCandleCounts, instrumentIDs := runs.CandlesNeeded(activeRuns)
	if err := candlesCache.WarmUp(ctx, queries, tfCandleCounts, instrumentIDs, time.Now()); err != nil {
		return err
	}
	log.Info("candle cache warmed up", "timeframes", len(tfCandleCounts), "instruments", len(instrumentIDs))
	js, err := jetstream.New(nc)
	if err != nil {
		return fmt.Errorf("jetstream: %w", err)
	}
	stopCandles, err := candle.SubscribeSnapshots(ctx, js, func(m candle.Message) {
		// The stream still holds the last session's candles; the stored ones
		// are better, as the history sync has corrected them.
		if m.StartAt.Before(calendar.DayStart(time.Now())) {
			return
		}
		candlesCache.Set(m)
	}, log.With("component", "candle-cache"))
	if err != nil {
		return err
	}
	defer stopCandles()

	// 5. Strategy runs: one goroutine each. The strategy-runs job starts the ones
	// created later. Stop runs after the scheduler's, so that job is done by then.
	runManager := runs.NewManager(queries, candlesCache, log.With("component", "strategy-runs"))
	defer runManager.Stop()
	for _, r := range activeRuns {
		runManager.Start(r)
	}

	// 6. Background jobs (jobs.go).
	sched, err := scheduler.New(log)
	if err != nil {
		return err
	}
	defer sched.Stop()
	if err := scheduleJobs(ctx, sched, queries, strategyRegistry, candlesCache, tfCandleCounts, instrumentIDs, runManager, log); err != nil {
		return err
	}
	sched.Start()
	// Answer the jobs page: list jobs and run one on request.
	if err := jobs.Serve(nc, "engine", sched, log); err != nil {
		return err
	}

	// 7. HTTP: health endpoints only (no UI, no API).
	router := httpserver.New(log, cfg.IsProd(), nil,
		httpserver.PostgresCheck(pool), httpserver.NATSCheck(nc))

	log.Info("engine starting", "health_addr", cfg.HealthAddr)
	err = httpserver.Run(ctx, cfg.HealthAddr, router) // blocks until shutdown
	log.Info("shutting down")
	return err
}
