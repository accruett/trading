// Package scheduler wraps gocron v2: IST, no overlapping runs, logging and
// panic recovery.
package scheduler

import (
	"context"
	"fmt"
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/go-co-op/gocron/v2"

	"github.com/accruett/trading/internal/config"
)

// JobFunc is a scheduled task. ctx is cancelled when the scheduler shuts down;
// long-running jobs must honour it.
type JobFunc func(ctx context.Context) error

// Scheduler runs named jobs in the exchange timezone (IST).
type Scheduler struct {
	s   gocron.Scheduler
	log *slog.Logger
}

// New creates a scheduler. Jobs are not run until Start is called.
func New(log *slog.Logger) (*Scheduler, error) {
	log = log.With("component", "scheduler")
	s, err := gocron.NewScheduler(
		gocron.WithLocation(config.IST),
		gocron.WithLogger(log), // *slog.Logger satisfies gocron.Logger
		gocron.WithStopTimeout(10*time.Second),
		gocron.WithGlobalJobOptions(
			// skip a run if the previous one is still going; never overlap
			gocron.WithSingletonMode(gocron.LimitModeReschedule),
		),
	)
	if err != nil {
		return nil, fmt.Errorf("create scheduler: %w", err)
	}
	return &Scheduler{s: s, log: log}, nil
}

// Cron registers fn on a standard 5-field cron expression evaluated in IST,
// e.g. "15 9 * * 1-5" = 09:15 IST on weekdays.
func (s *Scheduler) Cron(name string, expr string, fn JobFunc) error {
	return s.add(name, gocron.CronJob(expr, false), fn)
}

// Every registers fn to run at a fixed interval (first run after d).
func (s *Scheduler) Every(name string, d time.Duration, fn JobFunc) error {
	return s.add(name, gocron.DurationJob(d), fn)
}

// Once registers fn to run a single time, as soon as the scheduler starts.
// Stop cancels and waits for it like any other job.
func (s *Scheduler) Once(name string, fn JobFunc) error {
	return s.add(name, gocron.OneTimeJob(gocron.OneTimeJobStartImmediately()), fn)
}

// Start begins running jobs. It does not block.
func (s *Scheduler) Start() {
	s.s.Start()
	s.log.Info("scheduler started", "jobs", len(s.s.Jobs()), "tz", config.IST.String())
}

// Stop cancels job contexts and waits (up to 10s) for running jobs to finish.
func (s *Scheduler) Stop() {
	if err := s.s.Shutdown(); err != nil {
		s.log.Error("scheduler stop", "err", err)
	}
}

func (s *Scheduler) add(name string, jobDef gocron.JobDefinition, fn JobFunc) error {
	log := s.log.With("job", name)
	task := gocron.NewTask(func(ctx context.Context) {
		start := time.Now()
		defer func() {
			if r := recover(); r != nil {
				log.Error("job panicked", "panic", r, "duration", time.Since(start),
					"stack", string(debug.Stack()))
			}
		}()

		if err := fn(ctx); err != nil {
			log.Error("job failed", "err", err, "duration", time.Since(start))
			return
		}

		log.Debug("job done", "duration", time.Since(start))
	})

	if _, err := s.s.NewJob(jobDef, task, gocron.WithName(name)); err != nil {
		return fmt.Errorf("register job %s: %w", name, err)
	}

	return nil
}
