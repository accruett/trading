package ticker

import (
	"encoding/json"
	"fmt"
	"log/slog"

	"github.com/nats-io/nats.go"
)

// Subscribe calls onTick with every Tick published on subj (usually
// SubjectAll); invalid JSON is logged and dropped. onTick runs on one
// goroutine, in publish order: keep it fast.
func Subscribe(nc *nats.Conn, subj string, onTick func(Tick), log *slog.Logger) (*nats.Subscription, error) {
	sub, err := nc.Subscribe(subj, func(msg *nats.Msg) {
		var t Tick

		if err := json.Unmarshal(msg.Data, &t); err != nil {
			log.Warn("tick decode", "subject", msg.Subject, "err", err)
			return
		}

		onTick(t)
	})

	if err != nil {
		return nil, fmt.Errorf("subscribe %s: %w", subj, err)
	}

	return sub, nil
}
