package ticker

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"
)

// Subscribe calls onTick with every Tick published on subject (one token's
// Subject, or SubjectAll for every instrument). Messages that are not valid
// Tick JSON are logged and dropped. onTick runs on the subscription's own
// goroutine, one message at a time and in publish order: keep it fast, and
// lock anything it shares with other goroutines. messaging.Close drains the
// subscription on shutdown.
func Subscribe(nc *nats.Conn, subject string, onTick func(Tick), log *slog.Logger) (*nats.Subscription, error) {
	sub, err := nc.Subscribe(subject, func(msg *nats.Msg) {
		var t Tick

		if err := json.Unmarshal(msg.Data, &t); err != nil {
			log.Warn("tick decode", "subject", msg.Subject, "err", err)
			return
		}

		onTick(t)
	})

	if err != nil {
		return nil, fmt.Errorf("subscribe %s: %w", subject, err)
	}

	return sub, nil
}
