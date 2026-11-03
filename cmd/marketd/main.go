// Command marketd hosts the embedded NATS server and owns market data:
// ticks, candle building and historical sync. It never serves the UI.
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

	"github.com/accruett/trading/internal/broker/zerodha"
	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/httpserver"
	"github.com/accruett/trading/internal/logger"
	"github.com/accruett/trading/internal/market/instrument"
	"github.com/accruett/trading/internal/messaging"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/system/buildinfo"
	"github.com/accruett/trading/internal/system/heartbeat"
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
	log, err := logger.New(cfg.Log, "marketd", buildinfo.Version)
	if err != nil {
		return err
	}

	// ctx is cancelled on Ctrl+C or SIGTERM (systemctl stop).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	return serve(ctx, cfg, log)
}

// serve starts every component in dependency order and blocks until shutdown.
// Each cleanup is deferred right after its start; defers run in reverse order.
func serve(ctx context.Context, cfg config.Marketd, log *slog.Logger) error {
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

	// 2. NATS: marketd hosts the server; its own client connects in-process.
	natsServer, err := messaging.StartServer(cfg.NATS, log)
	if err != nil {
		return err
	}
	defer messaging.StopServer(natsServer)
	nc, err := messaging.ConnectInProcess("marketd", natsServer, log)
	if err != nil {
		return err
	}
	defer messaging.Close(nc)
	// JetStream streams are created here, e.g. js.CreateOrUpdateStream(...).

	// 3. Background jobs.
	sched, err := scheduler.New(log)
	if err != nil {
		return err
	}
	defer sched.Stop()
	if err := heartbeat.Schedule(ctx, sched, queries, "marketd"); err != nil {
		return err
	}
	if err := instrument.Schedule(ctx, sched, instrument.NewStore(pool), zerodha.Instruments, log); err != nil {
		return err
	}
	sched.Start()

	// 4. HTTP: health endpoints only (no UI, no API).
	router := httpserver.New(log, cfg.IsProd(), nil,
		httpserver.PostgresCheck(pool), httpserver.NATSCheck(nc))

	log.Info("marketd starting", "health_addr", cfg.HealthAddr)
	err = httpserver.Run(ctx, cfg.HealthAddr, router) // blocks until shutdown
	log.Info("shutting down")
	return err
}
