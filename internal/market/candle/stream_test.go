package candle

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/messaging"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

// testStream connects to an in-process NATS server that has the SNAPSHOT stream.
func testStream(ctx context.Context, t *testing.T) (*nats.Conn, jetstream.JetStream) {
	t.Helper()
	srv, err := messaging.StartServer(config.Natsd{Host: "127.0.0.1", Port: -1, StoreDir: t.TempDir()}, discard)
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	t.Cleanup(func() { messaging.StopServer(srv) })
	nc, err := messaging.ConnectInProcess("test", srv, discard)
	if err != nil {
		t.Fatalf("ConnectInProcess: %v", err)
	}
	t.Cleanup(func() { messaging.Close(nc) })
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("jetstream.New: %v", err)
	}
	if err := CreateOrUpdateSnapshotStream(ctx, js); err != nil {
		t.Fatalf("CreateOrUpdateSnapshotStream: %v", err)
	}
	return nc, js
}

// receive returns the next n candles by subject.
func receive(t *testing.T, got <-chan Message, n int) map[string]Message {
	t.Helper()
	out := make(map[string]Message)
	for range n {
		select {
		case m := <-got:
			out[snapshotSubject(m.TimeFrame, m.InstrumentID)] = m
		case <-time.After(5 * time.Second):
			t.Fatalf("timed out after %d of %d candles: %+v", len(out), n, out)
		}
	}
	return out
}

// TestSnapshotStream: a subscriber first gets only the last candle of each
// subject, then every update; a bad message is dropped.
func TestSnapshotStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	nc, js := testStream(ctx, t)

	b := snapBuilder()
	s := &snapshotter{b: b, nc: nc, log: discard}
	b.BuildFromTick(tick(100, snapAt(9, 20, 10)))
	s.publish(snapAt(9, 20, 11), true)
	b.BuildFromTick(tick(110, snapAt(9, 21, 5))) // closes the 09:20 1m candle
	s.publish(snapAt(9, 21, 6), true)            // same subject: closed 09:20, then forming 09:21
	if err := nc.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	// Flush does not wait for JetStream to store: wait for both snapshots (5 + 6 messages).
	stream, err := js.Stream(ctx, SnapshotStreamName)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	for {
		info, err := stream.Info(ctx)
		if err != nil {
			t.Fatalf("Info: %v", err)
		}
		if info.State.LastSeq == 11 {
			if info.State.Msgs != 11 { // the closed 09:20 candle is still there
				t.Fatalf("stream holds %d messages, want all 11", info.State.Msgs)
			}
			break
		}
		time.Sleep(5 * time.Millisecond)
	}

	got := make(chan Message, 20)
	stop, err := SubscribeSnapshots(ctx, js, func(m Message) { got <- m }, discard)
	if err != nil {
		t.Fatalf("SubscribeSnapshots: %v", err)
	}
	defer stop()

	first := receive(t, got, 5)
	if m := first["market.v1.candle.1m.1"]; !m.StartAt.Equal(snapAt(9, 21, 0)) || m.ClosePaise != 110 {
		t.Errorf("1m = %+v, want the forming 09:21 candle", m)
	}
	if m := first["market.v1.candle.5m.1"]; !m.StartAt.Equal(snapAt(9, 20, 0)) || m.OpenPaise != 100 || m.ClosePaise != 110 {
		t.Errorf("5m = %+v, want 09:20 with open 100, close 110", m)
	}

	if err := nc.Publish(snapshotSubject(TF1m, 1), []byte("not json")); err != nil {
		t.Fatalf("Publish bad: %v", err)
	}
	b.BuildFromTick(tick(120, snapAt(9, 21, 10)))
	s.publish(snapAt(9, 21, 11), true)
	for subj, m := range receive(t, got, 5) {
		if m.ClosePaise != 120 {
			t.Errorf("update %s = %+v, want close 120", subj, m)
		}
	}
}

// TestSnapshotterKeepsUnsavedClosedCandles: closed candles from snapshots between
// saves, and from a failed save, stay pending in order.
func TestSnapshotterKeepsUnsavedClosedCandles(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	nc, _ := testStream(ctx, t)
	pool, err := pgxpool.New(ctx, "postgres://x@127.0.0.1:1/x") // nothing listens: every save fails
	if err != nil {
		t.Fatalf("pgxpool.New: %v", err)
	}
	defer pool.Close()

	b := snapBuilder()
	s := &snapshotter{b: b, q: db.New(pool), nc: nc, log: discard}
	b.BuildFromTick(tick(100, snapAt(9, 20, 10)))
	b.BuildFromTick(tick(110, snapAt(9, 21, 5))) // closes 09:20
	s.publish(snapAt(9, 21, 6), true)
	forming := s.publish(snapAt(9, 21, 7), true) // no longer hands out 09:20
	s.save(ctx, time.Second, forming)
	checkMessages(t, "after a failed save", s.pending, msg(TF1m, snapAt(9, 20, 0)))

	b.BuildFromTick(tick(120, snapAt(9, 22, 5))) // closes 09:21
	s.publish(snapAt(9, 22, 6), true)
	checkMessages(t, "next snapshot", s.pending, msg(TF1m, snapAt(9, 20, 0)), msg(TF1m, snapAt(9, 21, 0)))
}
