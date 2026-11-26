package candle

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/accruett/trading/internal/db"
)

// Consume decodes and acks every candle on the stream (storing comes later)
// until the returned ConsumeContext is stopped.
func Consume(ctx context.Context, js jetstream.JetStream, _ *db.Queries, log *slog.Logger) (jetstream.ConsumeContext, error) {
	cons, err := js.CreateOrUpdateConsumer(ctx, StreamName, jetstream.ConsumerConfig{
		Durable:       "marketd-candle-store",
		FilterSubject: SubjectAll,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       30 * time.Second,
		MaxDeliver:    10,
	})

	if err != nil {
		return nil, fmt.Errorf("candle consumer: %w", err)
	}

	return cons.Consume(func(msg jetstream.Msg) {
		var m Message

		if err := json.Unmarshal(msg.Data(), &m); err != nil {
			log.Error("candle decode", "subject", msg.Subject(), "err", err)
			_ = msg.Term()
			return
		}
		// store the message
		_ = msg.Ack()
	})
}
