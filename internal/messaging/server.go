// Package messaging wraps NATS: the server and the client connection used by
// all binaries.
package messaging

import (
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats-server/v2/server"

	"github.com/accruett/trading/internal/config"
)

// StartServer starts an in-process NATS server with JetStream enabled.
// A negative cfg.Port disables the TCP listener (in-process clients only; tests).
func StartServer(cfg config.Natsd, log *slog.Logger) (*server.Server, error) {
	opts := &server.Options{
		ServerName: "natsd",
		Host:       cfg.Host,
		Port:       cfg.Port,
		DontListen: cfg.Port < 0,
		HTTPHost:   cfg.Host,
		HTTPPort:   cfg.HTTPPort,
		JetStream:  true,
		StoreDir:   cfg.StoreDir,
		NoSigs:     true, // the app owns signal handling and shutdown order
	}

	srv, err := server.NewServer(opts)
	if err != nil {
		return nil, fmt.Errorf("create nats server: %w", err)
	}
	srv.SetLoggerV2(&slogAdapter{log: log.With("component", "nats-server")}, false, false, false)

	go srv.Start()
	if !srv.ReadyForConnections(10 * time.Second) {
		srv.Shutdown()
		return nil, errors.New("nats server not ready within 10s")
	}
	log.Info("nats server ready", "listen", srv.ClientURL(), "store_dir", cfg.StoreDir)
	return srv, nil
}

// StopServer shuts the server down and waits until it has stopped.
func StopServer(srv *server.Server) {
	srv.Shutdown()
	srv.WaitForShutdown()
}

// slogAdapter routes the NATS server's own logs into slog (server.Logger interface).
type slogAdapter struct {
	log *slog.Logger
}

func (a *slogAdapter) Noticef(format string, v ...any) { a.log.Debug(fmt.Sprintf(format, v...)) }
func (a *slogAdapter) Warnf(format string, v ...any)   { a.log.Warn(fmt.Sprintf(format, v...)) }
func (a *slogAdapter) Errorf(format string, v ...any)  { a.log.Error(fmt.Sprintf(format, v...)) }
func (a *slogAdapter) Fatalf(format string, v ...any) {
	a.log.Error(fmt.Sprintf(format, v...), "fatal", true)
}
func (a *slogAdapter) Debugf(format string, v ...any) { a.log.Debug(fmt.Sprintf(format, v...)) }
func (a *slogAdapter) Tracef(format string, v ...any) { a.log.Debug(fmt.Sprintf(format, v...)) }
