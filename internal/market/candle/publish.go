package candle

import (
	"context"
	"encoding/json"
	"fmt"

	"github.com/nats-io/nats.go/jetstream"
)

// Message is the payload of a completed-candle message.
type Message struct {
	TimeFrame TimeFrame `json:"tf"`
	Candle
}

// Publish stores one completed candle in JetStream and waits for the server's ack.
func Publish(ctx context.Context, js jetstream.JetStream, c Candle, tf TimeFrame) error {
	data, err := json.Marshal(Message{tf, c})
	if err != nil {
		return fmt.Errorf("candle marshal: %w", err)
	}

	// Same candle published twice (retry) inside the Duplicates window is dropped.
	msgID := fmt.Sprintf("%s-%d-%d", tf, c.InstrumentID, c.StartAt.Unix())

	if _, err := js.Publish(ctx, subject(tf, c.InstrumentID), data, jetstream.WithMsgID(msgID)); err != nil {
		return fmt.Errorf("candle publish: %w", err)
	}
	return nil
}
