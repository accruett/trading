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
	"time"

	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/broker/session"
	"github.com/accruett/trading/internal/broker/zerodha"
	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/httpserver"
	"github.com/accruett/trading/internal/logger"
	"github.com/accruett/trading/internal/market/instrument"
	"github.com/accruett/trading/internal/market/ticker"
	"github.com/accruett/trading/internal/messaging"
	"github.com/accruett/trading/internal/scheduler"
	"github.com/accruett/trading/internal/system/buildinfo"
	"github.com/accruett/trading/internal/system/heartbeat"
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

	// 3. Ticker source, started in step 5: ticks published on NATS
	// (market.v1.tick.<token>), live from the Kite websocket for one user's
	// Kite session, connected only during trading sessions (market/calendar),
	// or made up around the clock in dev (MARKETD_TICKER_SOURCE=sim). Its
	// status is saved by a job in step 4, so it is decided first.
	tickerLog := log.With("component", "ticker")
	tickerStatus := ticker.NewStatus("off", len(tickerTokens))
	var runTicker func(ctx context.Context)
	switch {
	case cfg.TickerSource == config.TickerSim:
		tickerLog.Warn("ticker source is SIMULATED: made-up prices, not market data")
		if cfg.TickerUserID != 0 {
			tickerLog.Warn("MARKETD_TICKER_USER_ID is ignored with MARKETD_TICKER_SOURCE=sim", "user_id", cfg.TickerUserID)
		}
		stream := ticker.Simulated(time.Second)
		tickerStatus = ticker.NewStatus("sim", len(tickerTokens))
		runTicker = func(ctx context.Context) {
			ticker.RunAlways(ctx, stream, tickerTokens, nc, tickerStatus, time.Minute, tickerLog)
		}
	case cfg.TickerUserID != 0:
		key := cfg.SecretsKey.Key()
		stream := zerodha.Ticker(
			account.NewStore(queries, key),
			session.NewStore(queries, key),
			cfg.TickerUserID,
			tickerLog,
		)
		tickerStatus = ticker.NewStatus("kite", len(tickerTokens))
		runTicker = func(ctx context.Context) {
			ticker.Run(ctx, stream, tickerTokens, nc, tickerStatus, time.Minute, tickerLog)
		}
	default:
		log.Info("ticker disabled: MARKETD_TICKER_USER_ID not set")
	}

	// 4. Background jobs.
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
	if err := ticker.ScheduleStatus(ctx, sched, queries, tickerStatus); err != nil {
		return err
	}
	sched.Start()

	// 5. Start the ticker. The run loop blocks, so it gets its own goroutine;
	// shutdown waits for it before NATS and Postgres close.
	if runTicker != nil {
		// Own cancel, so the ticker also stops when serve returns early (e.g.
		// the health server fails to bind), not only on a signal.
		tickerCtx, cancelTicker := context.WithCancel(ctx)
		tickerDone := make(chan struct{})
		go func() {
			defer close(tickerDone)
			runTicker(tickerCtx)
		}()
		// Registered after messaging.Close(nc), so it runs first: the ticker
		// stops publishing before the NATS connection drains.
		defer func() {
			cancelTicker()
			<-tickerDone
		}()
	}

	// 6. HTTP: health endpoints only (no UI, no API).
	router := httpserver.New(log, cfg.IsProd(), nil,
		httpserver.PostgresCheck(pool), httpserver.NATSCheck(nc))

	log.Info("marketd starting", "health_addr", cfg.HealthAddr)
	err = httpserver.Run(ctx, cfg.HealthAddr, router) // blocks until shutdown
	log.Info("shutting down")
	return err
}
