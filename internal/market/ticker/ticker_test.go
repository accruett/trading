package ticker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestRunRetriesUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	calls := 0
	stream := func(_ context.Context, tokens []uint32, onTick func(Tick)) error {
		calls++
		if len(tokens) != 1 || tokens[0] != 7 {
			t.Errorf("tokens = %v, want [7]", tokens)
		}
		onTick(Tick{Token: 7})
		if calls == 3 {
			cancel() // the 3rd attempt runs until shutdown
			return nil
		}
		return errors.New("connection lost")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		Run(ctx, stream, []uint32{7}, time.Millisecond, discard)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after ctx was cancelled")
	}
	if calls != 3 {
		t.Errorf("stream called %d times, want 3", calls)
	}
}

func TestRunStopsDuringRetryDelay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := func(context.Context, []uint32, func(Tick)) error {
		time.AfterFunc(10*time.Millisecond, cancel) // cancelled while Run waits an hour
		return errors.New("connection lost")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		Run(ctx, stream, nil, time.Hour, discard)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("Run waited out retryDelay after ctx was cancelled")
	}
}
