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

func waitFor(t *testing.T, cond func() bool) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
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
	waitFor(t, func() bool { return runs.Load() >= 3 })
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
	waitFor(t, func() bool { return runs.Load() == 1 })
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
	waitFor(t, func() bool { return panics.Load() >= 2 && errs.Load() >= 2 })
	s.Stop()
}

func TestInvalidCronRejected(t *testing.T) {
	s := newScheduler(t)
	if err := s.Cron("bad", "not a cron", func(context.Context) error { return nil }); err == nil {
		t.Fatal("expected error for invalid cron expression")
	}
	s.Stop()
}

func TestJobsListsSortedWithSchedule(t *testing.T) {
	s := newScheduler(t)
	noop := func(context.Context) error { return nil }
	if err := s.Every("b-every", time.Hour, noop); err != nil {
		t.Fatal(err)
	}
	if err := s.CronOnStart("a-cron", "0 3 * * *", noop); err != nil {
		t.Fatal(err)
	}

	jobs := s.Jobs()
	if len(jobs) != 2 {
		t.Fatalf("jobs = %+v, want 2", jobs)
	}
	if jobs[0].Name != "a-cron" || jobs[0].Schedule != "on start · cron 0 3 * * *" {
		t.Errorf("jobs[0] = %+v", jobs[0])
	}
	if jobs[1].Name != "b-every" || jobs[1].Schedule != "every 1h0m0s" {
		t.Errorf("jobs[1] = %+v", jobs[1])
	}
}

func TestDuplicateNameRejected(t *testing.T) {
	s := newScheduler(t)
	noop := func(context.Context) error { return nil }
	if err := s.Cron("sync", "0 3 * * *", noop); err != nil {
		t.Fatal(err)
	}
	if err := s.Once("sync", noop); err == nil {
		t.Error("second job named sync was accepted")
	}
	if n := len(s.Jobs()); n != 1 {
		t.Errorf("jobs = %d, want 1", n)
	}
}

func TestCronOnStartRunsAtStartAndKeepsSchedule(t *testing.T) {
	s := newScheduler(t)
	var runs atomic.Int32
	if err := s.CronOnStart("nightly", "0 3 * * *", func(context.Context) error {
		runs.Add(1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Start()
	defer s.Stop()
	waitFor(t, func() bool { return runs.Load() == 1 })
	waitFor(t, func() bool { return !s.Jobs()[0].NextRun.IsZero() })
}

func TestRunNowWhileRunningIsRefused(t *testing.T) {
	s := newScheduler(t)
	started := make(chan struct{})
	release := make(chan struct{})
	var runs atomic.Int32
	if err := s.CronOnStart("sync", "0 3 * * *", func(context.Context) error {
		runs.Add(1)
		close(started)
		<-release
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Start()
	defer s.Stop()
	<-started // the start-up run is going

	if !s.Jobs()[0].Running {
		t.Error("Jobs does not report the run")
	}
	if err := s.RunNow("sync"); !errors.Is(err, scheduler.ErrJobRunning) {
		t.Errorf("err = %v, want ErrJobRunning", err)
	}
	close(release)
	waitFor(t, func() bool { return !s.Jobs()[0].Running })
	if n := runs.Load(); n != 1 {
		t.Errorf("runs = %d, want 1", n)
	}
}

func TestRunNowRunsJobOffSchedule(t *testing.T) {
	s := newScheduler(t)
	var runs atomic.Int32
	if err := s.Cron("nightly", "0 3 * * *", func(context.Context) error {
		runs.Add(1)
		return nil
	}); err != nil {
		t.Fatal(err)
	}
	s.Start()
	defer s.Stop()

	if err := s.RunNow("nightly"); err != nil {
		t.Fatalf("RunNow: %v", err)
	}
	waitFor(t, func() bool { return runs.Load() == 1 })
	if next := s.Jobs()[0].NextRun; next.IsZero() {
		t.Error("RunNow dropped the cron schedule")
	}
}

func TestRunNowUnknownJob(t *testing.T) {
	s := newScheduler(t)
	s.Start()
	defer s.Stop()
	if err := s.RunNow("missing"); !errors.Is(err, scheduler.ErrJobNotFound) {
		t.Errorf("err = %v, want ErrJobNotFound", err)
	}
}
