// Command trader serves the API and UI and owns migrations.
//
//	trader [serve]                  start the server (default)
//	trader migrate up|down|status   manage the database schema
//	trader version                  print build info
//	trader user create|set-password|disable|enable|list   manage users
//	trader ask "question"           ask the Assistant one question
//	trader eval [case...]           run Assistant eval cases (calls the model)
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/httpserver"
	"github.com/accruett/trading/internal/logger"
	"github.com/accruett/trading/internal/market/quote"
	"github.com/accruett/trading/internal/market/ticker"
	"github.com/accruett/trading/internal/messaging"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/system/buildinfo"
	"github.com/accruett/trading/internal/system/jobs"
	"github.com/accruett/trading/internal/system/logs"
	"github.com/accruett/trading/internal/ui"
)

func main() {
	if err := run(); err != nil {
		fmt.Fprintln(os.Stderr, "error:", err)
		os.Exit(1)
	}
}

func run() error {
	cmd := "serve"
	if len(os.Args) > 1 {
		cmd = os.Args[1]
	}
	if cmd == "version" {
		fmt.Printf("trader %s (commit %s, built %s)\n", buildinfo.Version, buildinfo.Commit, buildinfo.BuildTime)
		return nil
	}

	cfg, err := config.LoadTrader()
	if err != nil {
		return err
	}
	// migrate and user never attach the publisher: their logs stay on stdout.
	logPublisher := logs.NewPublisher("trader")
	log, err := logger.New(cfg.Log, "trader", buildinfo.Version, logPublisher)
	if err != nil {
		return err
	}

	// ctx is cancelled on Ctrl+C or SIGTERM (systemctl stop).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "serve":
		return serve(ctx, cfg, log, logPublisher)
	case "migrate":
		return runMigrate(ctx, cfg, log, os.Args[2:])
	case "user":
		return runUser(ctx, cfg, log, os.Args[2:])
	case "ask":
		return runAsk(ctx, cfg, log, os.Args[2:])
	case "eval":
		return runEval(ctx, cfg, log, os.Args[2:])
	default:
		return fmt.Errorf("unknown command %q (want: serve | migrate | user | ask | eval | version)", cmd)
	}
}

// serve starts every component in dependency order and blocks until shutdown.
//
// Each component's cleanup is deferred right after it starts. Go runs defers
// in reverse order, so on shutdown the HTTP server stops first and the
// database last; nothing is stopped while something still uses it.
func serve(ctx context.Context, cfg config.Trader, log *slog.Logger, logPublisher *logs.Publisher) error {
	// 1. Postgres. Migrations are never applied here; run `trader migrate up`.
	pool, err := db.Connect(ctx, cfg.DB, "trader")
	if err != nil {
		return err
	}
	defer pool.Close()
	if err := db.CheckSchema(ctx, cfg.DB.URL); err != nil {
		return err
	}
	queries := db.New(pool)

	// 2. NATS is hosted by natsd. If natsd is down, trader still starts and
	// reconnects in the background (/readyz reports 503 meanwhile).
	nc, err := messaging.Connect("trader", cfg.NATSURL, log)
	if err != nil {
		return err
	}
	defer messaging.Close(nc)
	// Log records go to NATS too (LOGS stream); stop runs before Close drains.
	stopLogs := logPublisher.Attach(nc)
	defer stopLogs()

	// Live prices: the latest tick per instrument, in memory only (empty after
	// a restart until the next tick). messaging.Close drains the subscription.
	quotes := quote.NewCache()
	if _, err := ticker.Subscribe(nc, ticker.SubjectAll, quotes.Set, log.With("component", "quotes")); err != nil {
		return err
	}

	// Log records from every binary (LOGS stream) into the logs table. It
	// retries in the background, so a missing natsd or stream never blocks
	// start-up; stopped before NATS drains.
	js, err := jetstream.New(nc)
	if err != nil {
		return fmt.Errorf("jetstream: %w", err)
	}
	stopLogStore := logs.Start(ctx, js, queries, log.With("component", "log-store"))
	defer stopLogStore()

	// 3. Background jobs (jobs.go).
	sched, err := scheduler.New(log)
	if err != nil {
		return err
	}
	defer sched.Stop()
	if err := scheduleJobs(ctx, sched, queries); err != nil {
		return err
	}
	sched.Start()
	// Answer the jobs page: list jobs and run one on request.
	if err := jobs.Serve(nc, "trader", sched, log); err != nil {
		return err
	}

	// 4. HTTP: every unmatched GET serves the embedded Angular UI.
	uiHandler, uiBuilt := ui.Handler()
	if !uiBuilt {
		log.Warn("UI not embedded; run `make web` before building trader")
	}
	router := httpserver.New(log, cfg.IsProd(), uiHandler,
		httpserver.PostgresCheck(pool), httpserver.NATSCheck(nc))

	// 5. API routes (routes.go).
	if err := registerRoutes(router, cfg, pool, queries, nc, quotes, log); err != nil {
		return err
	}

	log.Info("trader starting", "addr", cfg.HTTPAddr, "ui_embedded", uiBuilt)
	err = httpserver.Run(ctx, cfg.HTTPAddr, router) // blocks until shutdown
	log.Info("shutting down")
	return err
}
