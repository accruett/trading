package messaging

import (
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats-server/v2/server"
	"github.com/nats-io/nats.go"
)

// drainTimeout bounds how long Close waits for in-flight messages.
const drainTimeout = 5 * time.Second

// Connect dials the NATS server at url (trader → marketd).
//
// It never gives up reconnecting and succeeds even if NATS is not up yet:
// trader must keep serving the UI/API while marketd restarts.
func Connect(name, url string, log *slog.Logger) (*nats.Conn, error) {
	nc, err := nats.Connect(url, clientOptions(name, log)...)
	if err != nil {
		return nil, fmt.Errorf("nats connect %s: %w", url, err)
	}
	return nc, nil
}

// ConnectInProcess connects to a server running in this process (marketd →
// its own embedded server) without going through the network.
func ConnectInProcess(name string, srv *server.Server, log *slog.Logger) (*nats.Conn, error) {
	opts := append(clientOptions(name, log), nats.InProcessServer(srv))
	nc, err := nats.Connect(srv.ClientURL(), opts...)
	if err != nil {
		return nil, fmt.Errorf("nats connect in-process: %w", err)
	}
	return nc, nil
}

// Close drains nc (subscriptions finish their in-flight messages and pending
// publishes are flushed), then waits for the connection to close.
func Close(nc *nats.Conn) {
	if err := nc.Drain(); err != nil {
		nc.Close()
		return
	}
	// Drain runs in the background and closes the connection when done
	// (or after drainTimeout), so wait for that.
	deadline := time.Now().Add(drainTimeout + time.Second)
	for !nc.IsClosed() && time.Now().Before(deadline) {
		time.Sleep(20 * time.Millisecond)
	}
	nc.Close()
}

// clientOptions: reconnect forever and log every connection change.
func clientOptions(name string, log *slog.Logger) []nats.Option {
	log = log.With("component", "nats-client")
	return []nats.Option{
		nats.Name(name),
		nats.MaxReconnects(-1),
		nats.ReconnectWait(time.Second),
		nats.RetryOnFailedConnect(true),
		nats.DrainTimeout(drainTimeout),
		nats.ConnectHandler(func(nc *nats.Conn) {
			log.Info("nats connected", "url", nc.ConnectedUrl())
		}),
		nats.ReconnectHandler(func(nc *nats.Conn) {
			log.Info("nats reconnected", "url", nc.ConnectedUrl())
		}),
		nats.DisconnectErrHandler(func(_ *nats.Conn, err error) {
			if err != nil { // err is nil for an intentional close
				log.Warn("nats disconnected", "err", err)
			}
		}),
		nats.ErrorHandler(func(_ *nats.Conn, sub *nats.Subscription, err error) {
			subject := ""
			if sub != nil {
				subject = sub.Subject
			}
			log.Error("nats async error", "subject", subject, "err", err)
		}),
	}
}
