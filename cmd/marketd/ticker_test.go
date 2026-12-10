package main

import (
	"context"
	"io"
	"log/slog"
	"testing"
	"time"
)

func TestStartTickerStop(t *testing.T) {
	log := slog.New(slog.NewTextHandler(io.Discard, nil))

	t.Run("waits for a ticker that stops on cancel", func(t *testing.T) {
		stopped := false
		stop := startTicker(context.Background(), func(ctx context.Context) {
			<-ctx.Done()
			time.Sleep(50 * time.Millisecond) // e.g. closing the websocket
			stopped = true
		}, time.Minute, log)
		stop()
		if !stopped {
			t.Error("stop returned before the ticker finished")
		}
	})

	t.Run("gives up on a ticker stuck in backoff", func(t *testing.T) {
		release := make(chan struct{})
		defer close(release)
		stop := startTicker(context.Background(), func(context.Context) {
			<-release // ignores ctx, like the library's reconnect sleep
		}, 50*time.Millisecond, log)
		returned := make(chan struct{})
		go func() {
			stop()
			close(returned)
		}()
		select {
		case <-returned:
		case <-time.After(5 * time.Second):
			t.Fatal("stop did not return after its timeout")
		}
	})
}
