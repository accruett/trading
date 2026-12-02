// Package logs carries every binary's log records end to end: each binary
// publishes them to the LOGS stream (publish.go), trader stores them in the
// logs table, where they are kept 7 days (consume.go), and serves them to the
// UI (handler.go).
package logs

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/accruett/trading/internal/db"
)

// ConsumerName is trader's durable consumer on the LOGS stream.
const ConsumerName = "trader-log-store"

const (
	batchSize  = 500              // records per fetch, stored in one COPY
	fetchWait  = 2 * time.Second  // a fetch returns after this even if the batch is not full
	retryDelay = 10 * time.Second // after NATS or the stream is unavailable
)

// Start stores records from the LOGS stream until the returned stop is
// called. It never fails trader's start-up: while natsd or the stream is
// missing it retries in the background.
//
// Each batch is inserted with one COPY and then acked. A failed insert is not
// acked, so JetStream redelivers its records after 30 s, up to 20 times.
func Start(ctx context.Context, js jetstream.JetStream, q *db.Queries, log *slog.Logger) (stop func()) {
	ctx, cancel := context.WithCancel(ctx)
	exited := make(chan struct{})

	go func() {
		defer close(exited)
		for ctx.Err() == nil {
			err := run(ctx, js, q, log)
			if ctx.Err() != nil {
				return
			}
			log.Warn("log store paused, retrying", "retry_in", retryDelay, "err", err)
			select {
			case <-ctx.Done():
			case <-time.After(retryDelay):
			}
		}
	}()

	return func() {
		cancel()
		<-exited
	}
}

// run creates (or finds) the consumer and stores batches until a fetch fails.
func run(ctx context.Context, js jetstream.JetStream, q *db.Queries, log *slog.Logger) error {
	cons, err := js.CreateOrUpdateConsumer(ctx, StreamName, jetstream.ConsumerConfig{
		Durable:       ConsumerName,
		FilterSubject: SubjectAll,
		AckPolicy:     jetstream.AckExplicitPolicy,
		AckWait:       30 * time.Second,
		MaxDeliver:    20,
	})
	if err != nil {
		return fmt.Errorf("log consumer: %w", err)
	}

	for ctx.Err() == nil {
		batch, err := cons.Fetch(batchSize, jetstream.FetchMaxWait(fetchWait))
		if err != nil {
			return fmt.Errorf("log fetch: %w", err)
		}
		storeBatch(ctx, q, batch, log)
		if err := batch.Error(); err != nil {
			return fmt.Errorf("log fetch: %w", err)
		}
	}
	return nil
}

// storeBatch inserts the batch's records and acks them. A record that is not
// a valid log record is terminated (never redelivered).
func storeBatch(ctx context.Context, q *db.Queries, batch jetstream.MessageBatch, log *slog.Logger) {
	var rows []db.InsertLogsParams
	var msgs []jetstream.Msg
	for msg := range batch.Messages() {
		row, err := decode(msg.Data())
		if err != nil {
			log.Error("log record decode", "subject", msg.Subject(), "err", err)
			_ = msg.Term()
			continue
		}
		rows = append(rows, row)
		msgs = append(msgs, msg)
	}
	if len(rows) == 0 {
		return
	}

	if _, err := q.InsertLogs(ctx, rows); err != nil {
		if ctx.Err() == nil { // on shutdown the batch is simply redelivered later
			log.Error("log records save", "records", len(rows), "err", err)
		}
		return
	}
	for _, msg := range msgs {
		_ = msg.Ack()
	}
}

// decode turns one slog JSON record into a row: time, service, level and msg
// get their own columns, every other key goes to attrs.
func decode(data []byte) (db.InsertLogsParams, error) {
	var rec map[string]json.RawMessage
	if err := json.Unmarshal(data, &rec); err != nil {
		return db.InsertLogsParams{}, fmt.Errorf("not a JSON object: %w", err)
	}

	var row db.InsertLogsParams
	for key, dst := range map[string]any{
		slog.TimeKey:    &row.LoggedAt,
		"service":       &row.Service,
		slog.LevelKey:   &row.Level,
		slog.MessageKey: &row.Msg,
	} {
		raw, ok := rec[key]
		if !ok {
			return db.InsertLogsParams{}, fmt.Errorf("no %q key", key)
		}
		if err := json.Unmarshal(raw, dst); err != nil {
			return db.InsertLogsParams{}, fmt.Errorf("key %q: %w", key, err)
		}
		delete(rec, key)
	}

	attrs, err := json.Marshal(rec)
	if err != nil {
		return db.InsertLogsParams{}, fmt.Errorf("attrs: %w", err)
	}
	row.Attrs = attrs
	return row, nil
}
