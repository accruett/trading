// Package scheduler wraps gocron v2: IST, no overlapping runs, logging and
// panic recovery.
package scheduler

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"slices"
	"strings"
	"sync/atomic"
	"time"

	"github.com/go-co-op/gocron/v2"

	"github.com/accruett/trading/internal/config"
)

// JobFunc is a scheduled task. ctx is cancelled when the scheduler shuts down;
// long-running jobs must honour it.
type JobFunc func(ctx context.Context) error

// ErrJobNotFound is returned by RunNow for a name no job was registered with.
var ErrJobNotFound = errors.New("job not found")

// ErrJobRunning is returned by RunNow when the job is already running: the
// request is dropped, not queued.
var ErrJobRunning = errors.New("job already running")

// Job describes one registered job.
type Job struct {
	Name     string
	Schedule string    // "cron 0 3 * * *", "on start · cron 0 16 * * *", "every 15s", "once on start"
	Running  bool      // a run is in progress
	LastRun  time.Time // start of the last run; zero if it has not run
	NextRun  time.Time // zero if no run is scheduled
}

// Scheduler runs named jobs in the exchange timezone (IST). A name is one
// job: registering a name twice fails. Register every job before Start.
type Scheduler struct {
	s       gocron.Scheduler
	log     *slog.Logger
	running map[string]*atomic.Bool // by job name; filled before Start, read-only after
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
	return &Scheduler{s: s, log: log, running: map[string]*atomic.Bool{}}, nil
}

// Cron registers fn on a standard 5-field cron expression evaluated in IST,
// e.g. "15 9 * * 1-5" = 09:15 IST on weekdays.
func (s *Scheduler) Cron(name string, expr string, fn JobFunc) error {
	return s.add(name, "cron "+expr, gocron.CronJob(expr, false), fn)
}

// CronOnStart is Cron plus one run as soon as the scheduler starts. Both are
// the same job, so the start-up run and a cron or RunNow run never overlap.
func (s *Scheduler) CronOnStart(name string, expr string, fn JobFunc) error {
	return s.add(name, "on start · cron "+expr, gocron.CronJob(expr, false), fn,
		gocron.WithStartAt(gocron.WithStartImmediately()))
}

// Every registers fn to run at a fixed interval (first run after d).
func (s *Scheduler) Every(name string, d time.Duration, fn JobFunc) error {
	return s.add(name, "every "+d.String(), gocron.DurationJob(d), fn)
}

// Once registers fn to run a single time, as soon as the scheduler starts.
// Stop cancels and waits for it like any other job.
func (s *Scheduler) Once(name string, fn JobFunc) error {
	return s.add(name, "once on start", gocron.OneTimeJob(gocron.OneTimeJobStartImmediately()), fn)
}

// Jobs lists the registered jobs, sorted by name.
func (s *Scheduler) Jobs() []Job {
	var list []Job
	for _, j := range s.s.Jobs() {
		last, _ := j.LastRunStartedAt()
		next, _ := j.NextRun()
		running := s.running[j.Name()]
		list = append(list, Job{
			Name:     j.Name(),
			Schedule: scheduleOf(j),
			Running:  running != nil && running.Load(),
			LastRun:  last,
			NextRun:  next,
		})
	}
	slices.SortFunc(list, func(a, b Job) int { return strings.Compare(a.Name, b.Name) })
	return list
}

// RunNow starts the named job immediately on the scheduler's own goroutine
// and returns without waiting. Its schedule is unchanged. A job already
// running is not started again (ErrJobRunning).
func (s *Scheduler) RunNow(name string) error {
	idx := slices.IndexFunc(s.s.Jobs(), func(j gocron.Job) bool { return j.Name() == name })
	if idx < 0 {
		return fmt.Errorf("%w: %s", ErrJobNotFound, name)
	}
	if s.running[name].Load() {
		return fmt.Errorf("%w: %s", ErrJobRunning, name)
	}
	if err := s.s.Jobs()[idx].RunNow(); err != nil {
		return fmt.Errorf("run %s now: %w", name, err)
	}
	return nil
}

// scheduleOf reads the schedule text add stored as the job's tag.
func scheduleOf(j gocron.Job) string {
	if tags := j.Tags(); len(tags) > 0 {
		return tags[0]
	}
	return ""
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

func (s *Scheduler) add(name, schedule string, jobDef gocron.JobDefinition, fn JobFunc, opts ...gocron.JobOption) error {
	if _, taken := s.running[name]; taken {
		return fmt.Errorf("register job %s: name already used", name)
	}
	running := &atomic.Bool{}
	log := s.log.With("job", name)
	task := gocron.NewTask(func(ctx context.Context) {
		running.Store(true)
		defer running.Store(false)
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

	opts = append(opts, gocron.WithName(name), gocron.WithTags(schedule))
	if _, err := s.s.NewJob(jobDef, task, opts...); err != nil {
		return fmt.Errorf("register job %s: %w", name, err)
	}
	s.running[name] = running

	return nil
}
