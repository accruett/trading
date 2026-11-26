package candle

import (
	"context"
	"fmt"
	"strconv"
	"time"

	"github.com/nats-io/nats.go/jetstream"
)

const StreamName = "CANDLES"

const SubjectAll = "market.v1.candle.>"

// subject is e.g. market.v1.candle.1m.408065.
func subject(tf TimeFrame, token uint32) string {
	return "market.v1.candle." + tf.String() + "." + strconv.FormatUint(uint64(token), 10)
}

func CreateOrUpdateStream(ctx context.Context, js jetstream.JetStream) error {
	_, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:       StreamName,
		Subjects:   []string{SubjectAll},
		Storage:    jetstream.FileStorage,
		MaxAge:     24 * time.Hour,
		Duplicates: 59 * time.Second,
	})

	if err != nil {
		return fmt.Errorf("Create or Update JetStream error: %w", err)
	}

	return nil
}
