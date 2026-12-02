package logs

import (
	"bytes"
	"context"
	"fmt"
	"time"

	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"
)

// StreamName is the JetStream stream holding every binary's log records.
const StreamName = "LOGS"

// SubjectAll matches every log subject.
const SubjectAll = "system.v1.log.>"

// queueSize is how many records wait for NATS before new ones are dropped
// (a few seconds of a busy binary).
const queueSize = 4096

// subject is e.g. system.v1.log.marketd.
func subject(service string) string { return "system.v1.log." + service }

// Publisher is the io.Writer behind the logger's JSON handler for NATS (pass it
// to logger.New). It never blocks the caller: each record is queued and a
// background goroutine publishes it; when the queue is full the record is
// dropped (it is still on stdout).
type Publisher struct {
	subject string
	queue   chan []byte
}

// NewPublisher returns the publisher for service's records, published on
// system.v1.log.<service>. Records queue until Attach.
func NewPublisher(service string) *Publisher { return newPublisher(service, queueSize) }

func newPublisher(service string, size int) *Publisher {
	return &Publisher{subject: subject(service), queue: make(chan []byte, size)}
}

// Write queues one JSON record (slog writes each record in one call). It
// never fails, so a NATS problem never fails a log call.
func (pub *Publisher) Write(p []byte) (int, error) {
	// slog reuses p after Write returns, so queue a copy.
	rec := bytes.Clone(bytes.TrimSuffix(p, []byte("\n")))
	select {
	case pub.queue <- rec:
	default: // full: drop
	}
	return len(p), nil
}

// Attach starts publishing queued records on nc (core NATS, no ack), records
// logged before the call included. Call it once, right after connecting.
//
// The returned stop publishes what is still queued and returns; defer it
// after messaging.Close(nc) so it runs first and the drain flushes them.
// Records logged after stop stay on stdout only.
func (pub *Publisher) Attach(nc *nats.Conn) (stop func()) {
	done := make(chan struct{})
	exited := make(chan struct{})

	go func() {
		defer close(exited)
		for {
			select {
			case rec := <-pub.queue:
				// Errors (reconnect buffer full, closed) drop the record;
				// logging them here would queue yet another record.
				_ = nc.Publish(pub.subject, rec)
			case <-done:
				for {
					select {
					case rec := <-pub.queue:
						_ = nc.Publish(pub.subject, rec)
					default:
						return
					}
				}
			}
		}
	}()

	return func() {
		close(done)
		<-exited
	}
}

// CreateOrUpdateStream declares the LOGS stream; marketd calls it once at
// start. It keeps a day of records as a buffer for trader, capped in size so
// a log storm cannot fill the disk.
func CreateOrUpdateStream(ctx context.Context, js jetstream.JetStream) error {
	_, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{
		Name:     StreamName,
		Subjects: []string{SubjectAll},
		Storage:  jetstream.FileStorage,
		MaxAge:   24 * time.Hour,
		MaxBytes: 1 << 30, // 1 GiB
		Discard:  jetstream.DiscardOld,
	})
	if err != nil {
		return fmt.Errorf("logs stream: %w", err)
	}
	return nil
}
