// Command trader serves the API and the embedded UI, runs trading logic and
// owns database migrations.
//
//	trader [serve]                  start the server (default)
//	trader migrate up|down|status   manage the database schema
//	trader version                  print build info
//	trader user create|set-password|disable|enable|list   manage users
package main

import (
	"context"
	"fmt"
	"log/slog"
	"os"
	"os/signal"
	"syscall"
	"time"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/broker/session"
	"github.com/accruett/trading/internal/broker/zerodha"
	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/httpserver"
	"github.com/accruett/trading/internal/logger"
	"github.com/accruett/trading/internal/market/quote"
	"github.com/accruett/trading/internal/market/ticker"
	"github.com/accruett/trading/internal/messaging"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/system/buildinfo"
	"github.com/accruett/trading/internal/system/heartbeat"
	"github.com/accruett/trading/internal/ui"
	"github.com/accruett/trading/internal/user/auth"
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
	log, err := logger.New(cfg.Log, "trader", buildinfo.Version)
	if err != nil {
		return err
	}

	// ctx is cancelled on Ctrl+C or SIGTERM (systemctl stop).
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	switch cmd {
	case "serve":
		return serve(ctx, cfg, log)
	case "migrate":
		return runMigrate(ctx, cfg, log, os.Args[2:])
	case "user":
		return runUser(ctx, cfg, log, os.Args[2:])
	default:
		return fmt.Errorf("unknown command %q (want: serve | migrate | user | version)", cmd)
	}
}

// serve starts every component in dependency order and blocks until shutdown.
//
// Each component's cleanup is deferred right after it starts. Go runs defers
// in reverse order, so on shutdown the HTTP server stops first and the
// database last; nothing is stopped while something still uses it.
func serve(ctx context.Context, cfg config.Trader, log *slog.Logger) error {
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

	// 2. NATS is hosted by marketd. If marketd is down, trader still starts and
	// reconnects in the background (/readyz reports 503 meanwhile).
	nc, err := messaging.Connect("trader", cfg.NATSURL, log)
	if err != nil {
		return err
	}
	defer messaging.Close(nc)

	// Live prices: the latest tick per instrument, in memory only (empty after
	// a restart until the next tick). messaging.Close drains the subscription.
	quotes := quote.NewCache()
	if _, err := ticker.Subscribe(nc, ticker.SubjectAll, quotes.Set, log.With("component", "quotes")); err != nil {
		return err
	}

	// 3. Background jobs. Register every job before sched.Start().
	sched, err := scheduler.New(log)
	if err != nil {
		return err
	}
	defer sched.Stop()
	if err := heartbeat.Schedule(ctx, sched, queries, "trader"); err != nil {
		return err
	}
	if err := auth.ScheduleCleanup(sched, queries); err != nil {
		return err
	}
	sched.Start()

	// 4. HTTP: every unmatched GET serves the embedded Angular UI.
	uiHandler, uiBuilt := ui.Handler()
	if !uiBuilt {
		log.Warn("UI not embedded; run `make web` before building trader")
	}
	router := httpserver.New(log, cfg.IsProd(), uiHandler,
		httpserver.PostgresCheck(pool), httpserver.NATSCheck(nc))

	// 5. Routes: one line per feature.
	// /healthz and /readyz live on router, so they stay public.
	api := router.Group("/api/v1", auth.CrossOrigin())
	auth.RegisterRoutes(api, queries, queries, cfg.IsProd(), time.Now)
	authed := api.Group("", auth.RequireUser(queries)) // everything below needs a login
	heartbeat.RegisterRoutes(authed, queries)
	quote.RegisterRoutes(authed, quotes)
	ticker.RegisterRoutes(authed, queries)
	accounts := account.NewStore(queries, cfg.SecretsKey.Key())
	account.RegisterRoutes(authed, accounts)
	sessions := session.NewStore(queries, cfg.SecretsKey.Key())
	session.RegisterRoutes(authed, sessions, accounts, brokerLogins(), cfg.IsProd(), time.Now)

	log.Info("trader starting", "addr", cfg.HTTPAddr, "ui_embedded", uiBuilt)
	err = httpserver.Run(ctx, cfg.HTTPAddr, router) // blocks until shutdown
	log.Info("shutting down")
	return err
}

// brokerLogins maps each broker a user can log in to onto its session.Factory.
func brokerLogins() map[string]session.Factory {
	return map[string]session.Factory{
		zerodha.Broker: zerodha.New,
	}
}
