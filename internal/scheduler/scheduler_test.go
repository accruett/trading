package scheduler_test

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/accruett/trading/internal/scheduler"
)

func newScheduler(t *testing.T) *scheduler.Scheduler {
	t.Helper()
	s, err := scheduler.New(slog.New(slog.NewTextHandler(io.Discard, nil)))
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	return s
}

func waitFor(t *testing.T, timeout time.Duration, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for !cond() {
		if time.Now().After(deadline) {
			t.Fatal("condition not met before timeout")
		}
		time.Sleep(5 * time.Millisecond)
	}
}

func TestEveryRunsRepeatedly(t *testing.T) {
	s := newScheduler(t)
	var runs atomic.Int32
	if err := s.Every("count", 10*time.Millisecond, func(context.Context) error {
		runs.Add(1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Start()
	waitFor(t, 2*time.Second, func() bool { return runs.Load() >= 3 })
	s.Stop()
}

func TestOnceRunsOnceOnStart(t *testing.T) {
	s := newScheduler(t)
	var runs atomic.Int32
	if err := s.Once("once", func(context.Context) error {
		runs.Add(1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	time.Sleep(50 * time.Millisecond)
	if runs.Load() != 0 {
		t.Fatal("ran before Start")
	}
	s.Start()
	waitFor(t, 2*time.Second, func() bool { return runs.Load() == 1 })
	time.Sleep(50 * time.Millisecond)
	s.Stop()
	if n := runs.Load(); n != 1 {
		t.Errorf("runs = %d, want 1", n)
	}
}

func TestStopCancelsJobContext(t *testing.T) {
	s := newScheduler(t)
	started := make(chan struct{})
	cancelled := make(chan struct{})
	var once sync.Once
	if err := s.Every("long", 10*time.Millisecond, func(ctx context.Context) error {
		once.Do(func() { close(started) })
		<-ctx.Done()
		close(cancelled)
		return ctx.Err()
	}); err != nil {
		t.Fatal(err)
	}
	s.Start()
	<-started
	s.Stop()
	select {
	case <-cancelled:
	case <-time.After(time.Second):
		t.Fatal("job context was not cancelled on shutdown")
	}
}

func TestPanicAndErrorDoNotStopScheduler(t *testing.T) {
	s := newScheduler(t)
	var panics, errs atomic.Int32
	_ = s.Every("panics", 10*time.Millisecond, func(context.Context) error {
		panics.Add(1)
		panic("boom")
	})
	_ = s.Every("errors", 10*time.Millisecond, func(context.Context) error {
		errs.Add(1)
		return errors.New("failed")
	})
	s.Start()
	waitFor(t, 2*time.Second, func() bool { return panics.Load() >= 2 && errs.Load() >= 2 })
	s.Stop()
}

func TestInvalidCronRejected(t *testing.T) {
	s := newScheduler(t)
	if err := s.Cron("bad", "not a cron", func(context.Context) error { return nil }); err == nil {
		t.Fatal("expected error for invalid cron expression")
	}
	s.Stop()
}
