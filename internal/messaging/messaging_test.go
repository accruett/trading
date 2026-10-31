package messaging_test

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/nats-io/nats.go/jetstream"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/messaging"
)

func TestEmbeddedServerWithJetStream(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()

	srv, err := messaging.StartServer(config.NATSServer{Host: "127.0.0.1", Port: -1, StoreDir: t.TempDir()}, log)
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	defer messaging.StopServer(srv)

	nc, err := messaging.ConnectInProcess("test", srv, log)
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}

	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("jetstream.New: %v", err)
	}
	stream, err := js.CreateOrUpdateStream(ctx, jetstream.StreamConfig{Name: "TEST", Subjects: []string{"test.>"}})
	if err != nil {
		t.Fatalf("CreateOrUpdateStream: %v", err)
	}

	if _, err := js.Publish(ctx, "test.hello", []byte("hi")); err != nil {
		t.Fatalf("Publish: %v", err)
	}
	info, err := stream.Info(ctx)
	if err != nil {
		t.Fatalf("Info: %v", err)
	}
	if info.State.Msgs != 1 {
		t.Fatalf("msgs = %d, want 1", info.State.Msgs)
	}

	messaging.Close(nc)
	if !nc.IsClosed() {
		t.Fatal("connection not closed after Close")
	}
}
