package candle_test

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/messaging"
)

// newJetStream starts an embedded NATS server with JetStream and creates the
// CANDLES stream on it.
func newJetStream(ctx context.Context, t *testing.T, log *slog.Logger) jetstream.JetStream {
	t.Helper()
	srv, err := messaging.StartServer(config.Natsd{Host: "127.0.0.1", Port: -1, StoreDir: t.TempDir()}, log)
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	t.Cleanup(func() { messaging.StopServer(srv) })

	nc, err := messaging.ConnectInProcess("test", srv, log)
	if err != nil {
		t.Fatalf("ConnectInProcess: %v", err)
	}
	t.Cleanup(func() { messaging.Close(nc) })

	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("jetstream.New: %v", err)
	}
	if err := candle.CreateOrUpdateStream(ctx, js); err != nil {
		t.Fatalf("CreateOrUpdateStream: %v", err)
	}
	return js
}

func TestPublishDedup(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	js := newJetStream(ctx, t, log)

	c := candle.Candle{
		InstrumentID: 1042,
		StartAt:      ist(9, 15, 0),
		OpenPaise:    187450,
		HighPaise:    187900,
		LowPaise:     187100,
		ClosePaise:   187600,
		Volume:       5200,
	}
	next := c
	next.StartAt = ist(9, 20, 0)

	// The same candle twice (a retry) is stored once; the next bucket is new.
	for _, p := range []candle.Candle{c, c, next} {
		if err := candle.Publish(ctx, js, p, candle.TF5m); err != nil {
			t.Fatalf("Publish: %v", err)
		}
	}

	stream, err := js.Stream(ctx, candle.StreamName)
	if err != nil {
		t.Fatalf("Stream: %v", err)
	}
	info, err := stream.Info(ctx)
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if info.State.Msgs != 2 {
		t.Fatalf("msgs = %d, want 2 (duplicate not dropped)", info.State.Msgs)
	}

	raw, err := stream.GetMsg(ctx, 1)
	if err != nil {
		t.Fatalf("GetMsg: %v", err)
	}
	if want := "market.v1.candle.5m.1042"; raw.Subject != want {
		t.Errorf("subject = %q, want %q", raw.Subject, want)
	}
	// The wire format: tf as its label, snake_case fields like the tick JSON.
	var wire map[string]any
	if err := json.Unmarshal(raw.Data, &wire); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if wire["tf"] != "5m" || wire["instrument_id"] != float64(1042) || wire["close_paise"] != float64(187600) {
		t.Errorf("wire = %s, want tf \"5m\", instrument_id and close_paise in snake_case", raw.Data)
	}

	var got candle.Message
	if err := json.Unmarshal(raw.Data, &got); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if got.TimeFrame != candle.TF5m || got.InstrumentID != c.InstrumentID || !got.StartAt.Equal(c.StartAt) ||
		got.OpenPaise != c.OpenPaise || got.HighPaise != c.HighPaise || got.LowPaise != c.LowPaise ||
		got.ClosePaise != c.ClosePaise || got.Volume != c.Volume {
		t.Errorf("decoded = %+v, want tf %v and %+v", got, candle.TF5m, c)
	}
}
