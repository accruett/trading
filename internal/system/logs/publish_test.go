package logs

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/messaging"
)

func TestPublisherPublishesToLogsStream(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))

	srv, err := messaging.StartServer(config.Natsd{Host: "127.0.0.1", Port: -1, StoreDir: t.TempDir()}, quiet)
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	defer messaging.StopServer(srv)
	nc, err := messaging.ConnectInProcess("test", srv, quiet)
	if err != nil {
		t.Fatalf("ConnectInProcess: %v", err)
	}
	defer messaging.Close(nc)
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("jetstream.New: %v", err)
	}
	if err := CreateOrUpdateStream(ctx, js); err != nil {
		t.Fatalf("CreateOrUpdateStream: %v", err)
	}

	pub := newPublisher("marketd", 16)
	log := slog.New(slog.NewJSONHandler(pub, nil)).With("service", "marketd")

	// A record logged before Attach is queued and published once attached.
	log.Info("before attach")
	stop := pub.Attach(nc)
	log.Info("after attach", "component", "candles")
	stop()
	if err := nc.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	stream, err := js.Stream(ctx, StreamName)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	waitForMsgs(ctx, t, stream, 2)

	for seq, wantMsg := range map[uint64]string{1: "before attach", 2: "after attach"} {
		raw, err := stream.GetMsg(ctx, seq)
		if err != nil {
			t.Fatalf("GetMsg(%d): %v", seq, err)
		}
		if want := "system.v1.log.marketd"; raw.Subject != want {
			t.Errorf("subject = %q, want %q", raw.Subject, want)
		}
		if raw.Data[len(raw.Data)-1] == '\n' {
			t.Errorf("data %q ends in a newline", raw.Data)
		}
		var rec map[string]any
		if err := json.Unmarshal(raw.Data, &rec); err != nil {
			t.Fatalf("decode %s: %v", raw.Data, err)
		}
		if rec["msg"] != wantMsg || rec["service"] != "marketd" {
			t.Errorf("record %d = %s, want msg %q and service marketd", seq, raw.Data, wantMsg)
		}
	}
}

// waitForMsgs waits until the stream has stored n messages: core publishes
// are stored asynchronously.
func waitForMsgs(ctx context.Context, t *testing.T, stream jetstream.Stream, n uint64) {
	t.Helper()
	for {
		info, err := stream.Info(ctx)
		if err != nil {
			t.Fatalf("Info: %v", err)
		}
		if info.State.Msgs == n {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("stream has %d msgs, want %d", info.State.Msgs, n)
		case <-time.After(10 * time.Millisecond):
		}
	}
}

func TestPublisherDropsWhenFullWithoutBlocking(t *testing.T) {
	pub := newPublisher("trader", 2)
	for range 5 {
		n, err := pub.Write([]byte(`{"msg":"x"}` + "\n"))
		if n != 12 || err != nil {
			t.Fatalf("Write = %d, %v; want 12, nil", n, err)
		}
	}
	if got := len(pub.queue); got != 2 {
		t.Errorf("queued %d records, want 2 (the rest dropped)", got)
	}
}

func TestPublisherCopiesTheRecord(t *testing.T) {
	pub := newPublisher("trader", 2)
	buf := []byte(`{"msg":"a"}`)
	_, _ = pub.Write(buf)
	buf[8] = 'b' // slog reuses its buffer after Write
	if got := string(<-pub.queue); got != `{"msg":"a"}` {
		t.Errorf("queued %s, want the record as written", got)
	}
}
