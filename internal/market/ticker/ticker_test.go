package ticker

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestRunSessionRetriesUntilCancelled(t *testing.T) {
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
		runSession(ctx, stream, []uint32{7}, time.Millisecond, discard)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("runSession did not return after ctx was cancelled")
	}
	if calls != 3 {
		t.Errorf("stream called %d times, want 3", calls)
	}
}

func TestRunSessionStopsDuringRetryDelay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := func(context.Context, []uint32, func(Tick)) error {
		time.AfterFunc(10*time.Millisecond, cancel) // cancelled while runSession waits an hour
		return errors.New("connection lost")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		runSession(ctx, stream, nil, time.Hour, discard)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("runSession waited out retryDelay after ctx was cancelled")
	}
}

func TestRunSessionStopsAtDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	stream := func(ctx context.Context, _ []uint32, _ func(Tick)) error {
		<-ctx.Done() // a healthy stream runs until the session window ends
		return nil
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		runSession(ctx, stream, nil, time.Hour, discard)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("runSession did not return at the window's end")
	}
}

func TestWindow(t *testing.T) {
	ist := func(day string, hour, minute int) time.Time {
		d, err := time.ParseInLocation(time.DateOnly, day, config.IST)
		if err != nil {
			t.Fatal(err)
		}
		return d.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	}

	tests := []struct {
		name       string
		now        time.Time
		start, end time.Time
	}{
		{"before pre-open", ist("2026-11-05", 7, 0), ist("2026-11-05", 8, 55), ist("2026-11-05", 15, 45)},
		{"mid-session", ist("2026-11-05", 11, 0), ist("2026-11-05", 8, 55), ist("2026-11-05", 15, 45)},
		{"after close: next day", ist("2026-11-05", 15, 30), ist("2026-11-06", 8, 55), ist("2026-11-06", 15, 45)},
		{"friday evening: monday", ist("2026-11-13", 18, 0), ist("2026-11-16", 8, 55), ist("2026-11-16", 15, 45)},
		{"holiday skipped", ist("2026-11-09", 18, 0), ist("2026-11-11", 8, 55), ist("2026-11-11", 15, 45)},
		{"muhurat on a sunday", ist("2026-11-06", 18, 0), ist("2026-11-08", 14, 0), ist("2026-11-08", 15, 45)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end, ok := window(tt.now)
			if !ok {
				t.Fatal("window: no session")
			}
			if !start.Equal(tt.start) || !end.Equal(tt.end) {
				t.Errorf("window = [%v, %v], want [%v, %v]", start, end, tt.start, tt.end)
			}
		})
	}

	t.Run("no holiday data", func(t *testing.T) {
		if _, _, ok := window(ist("2026-12-31", 18, 0)); ok {
			t.Error("window: got a session in a year without holiday data")
		}
	})
}
