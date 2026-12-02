// Command natsd runs the NATS server (with JetStream) that every other binary
// connects to.
//
//	natsd           start the service
//	natsd version   print build info
//
// Health and introspection come from the server's own monitoring listener
// (NATS_HTTP_PORT): /healthz (200 when the server and JetStream are healthy),
// /varz, /jsz (streams, storage) and /connz (connected clients).
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"syscall"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/logger"
	"github.com/accruett/trading/internal/messaging"
	"github.com/accruett/trading/internal/system/buildinfo"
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
		fmt.Printf("natsd %s (commit %s, built %s)\n", buildinfo.Version, buildinfo.Commit, buildinfo.BuildTime)
		return nil
	}

	cfg, err := config.LoadNatsd()
	if err != nil {
		return err
	}

	logPublisher := logs.NewPublisher("natsd")
	log, err := logger.New(cfg.Log, "natsd", buildinfo.Version, logPublisher)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	srv, err := messaging.StartServer(cfg, log)
	if err != nil {
		return err
	}
	defer messaging.StopServer(srv)

	// natsd's own log records go to NATS too, over an in-process connection
	// to itself. The publisher sends from its own goroutine, so the server
	// logging never waits on its own connection.
	nc, err := messaging.ConnectInProcess("natsd", srv, log)
	if err != nil {
		return err
	}
	defer messaging.Close(nc)
	stopLogs := logPublisher.Attach(nc)
	defer stopLogs()

	stopped := make(chan struct{})

	go func() {
		srv.WaitForShutdown()
		close(stopped)
	}()

	select {
	case <-ctx.Done():
		log.Info("shutting down")
		return nil
	case <-stopped:
		return errors.New("nats server stopped unexpectedly")
	}
}
