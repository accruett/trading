package candle

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"strconv"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// SnapshotStreamName is the JetStream stream holding the latest candles per
// timeframe and instrument.
const SnapshotStreamName = "SNAPSHOT"

// SnapshotSubjectAll matches every candle subject.
const SnapshotSubjectAll = "market.v1.candle.>"

const snapshotSubjectPrefix = "market.v1.candle."

// snapshotSubject is the subject of one timeframe and instrument, e.g. market.v1.candle.5m.1042.
func snapshotSubject(tf TimeFrame, instrumentID int64) string {
	return snapshotSubjectPrefix + tf.String() + "." + strconv.FormatInt(instrumentID, 10)
}

// CreateOrUpdateSnapshotStream declares the SNAPSHOT stream; marketd calls it
// once at start. It keeps the last 5 messages of each subject: at one snapshot
// every 100 ms, a subscriber has about 400 ms to read a closed candle before
// newer forming ones push it out.
func CreateOrUpdateSnapshotStream(ctx context.Context, js jetstream.JetStream) error {
	_, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:              SnapshotStreamName,
		Subjects:          []string{SnapshotSubjectAll},
		Storage:           jetstream.FileStorage, // survives a natsd restart; only marketd's start creates it
		MaxAge:            24 * time.Hour,
		MaxBytes:          1 << 30, // 1 GiB
		Discard:           jetstream.DiscardOld,
		MaxMsgsPerSubject: 5,
	})
	if err != nil {
		return fmt.Errorf("snapshot stream: %w", err)
	}
	return nil
}

// publishSnapshot publishes the closed candles, then the forming ones, without
// waiting for acks. While NATS is down it publishes nothing: the next snapshot
// replaces this one, and old candles would fill the reconnect buffer that
// ticks and logs share.
func publishSnapshot(nc *nats.Conn, s snapshot) error {
	if !nc.IsConnected() {
		return nil
	}

	for _, messages := range [][]Message{s.closedCandles, s.formingCandles} {
		for _, m := range messages {
			data, err := json.Marshal(m)
			if err != nil {
				return fmt.Errorf("marshal candle: %w", err)
			}
			if err := nc.Publish(snapshotSubject(m.TimeFrame, m.InstrumentID), data); err != nil {
				return fmt.Errorf("publish candle: %w", err)
			}
		}
	}
	return nil
}

// SubscribeSnapshots calls onCandle with the last candle of every timeframe and
// instrument, then with updates as they come, until stop is called. A
// subscriber more than about 400 ms behind (slow or disconnected) can miss
// updates, a candle's final one included. It fails if the SNAPSHOT stream does
// not exist yet. onCandle runs on one goroutine, in publish order: keep it
// fast. Invalid JSON is logged and dropped.
func SubscribeSnapshots(ctx context.Context, js jetstream.JetStream, onCandle func(Message), log *slog.Logger) (stop func(), err error) {
	// Ordered: no acks, and it carries on by itself after a reconnect.
	cons, err := js.OrderedConsumer(ctx, SnapshotStreamName, jetstream.OrderedConsumerConfig{
		FilterSubjects: []string{SnapshotSubjectAll},
		DeliverPolicy:  jetstream.DeliverLastPerSubjectPolicy,
	})
	if err != nil {
		return nil, fmt.Errorf("snapshot consumer: %w", err)
	}

	cc, err := cons.Consume(func(msg jetstream.Msg) {
		var m Message
		if err := json.Unmarshal(msg.Data(), &m); err != nil {
			log.Warn("candle decode", "subject", msg.Subject(), "err", err)
			return
		}
		onCandle(m)
	}, jetstream.ConsumeErrHandler(func(_ jetstream.ConsumeContext, err error) {
		log.Warn("candle consume", "err", err)
	}))
	if err != nil {
		return nil, fmt.Errorf("consume snapshots: %w", err)
	}

	return cc.Stop, nil
}
