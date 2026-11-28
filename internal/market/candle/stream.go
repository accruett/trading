package candle

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

// StreamName is the JetStream stream holding completed candles.
const StreamName = "CANDLES"

// SubjectAll matches every completed-candle subject.
const SubjectAll = "market.v1.candle.>"

// subject is e.g. market.v1.candle.1m.1042.
func subject(tf TimeFrame, id int64) string {
	return "market.v1.candle." + tf.String() + "." + strconv.FormatInt(id, 10)
}

// CreateOrUpdateStream declares the CANDLES stream; marketd calls it once at start.
func CreateOrUpdateStream(ctx context.Context, js jetstream.JetStream) error {
	_, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:       StreamName,
		Subjects:   []string{SubjectAll},
		Storage:    jetstream.FileStorage,
		MaxAge:     24 * time.Hour,
		Duplicates: 59 * time.Second,
	})

	if err != nil {
		return fmt.Errorf("candle stream: %w", err)
	}

	return nil
}
