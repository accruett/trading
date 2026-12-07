// Package jobs lists every binary's scheduled jobs and runs one on demand.
// Each binary answers NATS requests for its own scheduler (Serve); trader's
// API asks them (RegisterRoutes).
package jobs

import (
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/accruett/trading/internal/scheduler"
)

// Subjects, %s = service name.
const (
	subjectList = "system.v1.jobs.%s.list"
	subjectRun  = "system.v1.jobs.%s.run"
)

// Services are the binaries that run a scheduler, in display order.
var Services = []string{"marketd", "trader", "engine"}

// jobInfo is one job on the wire and in the API.
type jobInfo struct {
	Name     string    `json:"name"`
	Schedule string    `json:"schedule"`
	Running  bool      `json:"running"`
	LastRun  time.Time `json:"last_run,omitzero"`
	NextRun  time.Time `json:"next_run,omitzero"`
}

type listReply struct {
	Jobs []jobInfo `json:"jobs"`
}

type runRequest struct {
	Name string `json:"name"`
}

type runReply struct {
	NotFound bool   `json:"not_found,omitempty"`
	Running  bool   `json:"running,omitempty"` // already running: not started again
	Error    string `json:"error,omitempty"`
}

// Serve answers list and run requests for sched on service's subjects.
// messaging.Close drains the subscriptions on shutdown.
func Serve(nc *nats.Conn, service string, sched *scheduler.Scheduler, log *slog.Logger) error {
	log = log.With("component", "jobs")

	if _, err := nc.Subscribe(fmt.Sprintf(subjectList, service), func(m *nats.Msg) {
		r := listReply{Jobs: []jobInfo{}}
		for _, j := range sched.Jobs() {
			r.Jobs = append(r.Jobs, jobInfo{Name: j.Name, Schedule: j.Schedule, Running: j.Running, LastRun: j.LastRun, NextRun: j.NextRun})
		}
		respond(m, r, log)
	}); err != nil {
		return fmt.Errorf("subscribe jobs list: %w", err)
	}

	if _, err := nc.Subscribe(fmt.Sprintf(subjectRun, service), func(m *nats.Msg) {
		respond(m, run(m.Data, sched, log), log)
	}); err != nil {
		return fmt.Errorf("subscribe jobs run: %w", err)
	}
	return nil
}

// run decodes a run request and starts the job.
func run(data []byte, sched *scheduler.Scheduler, log *slog.Logger) runReply {
	var req runRequest
	if err := json.Unmarshal(data, &req); err != nil {
		return runReply{Error: "bad request"}
	}
	err := sched.RunNow(req.Name)
	switch {
	case errors.Is(err, scheduler.ErrJobNotFound):
		return runReply{NotFound: true}
	case errors.Is(err, scheduler.ErrJobRunning):
		return runReply{Running: true}
	case err != nil:
		return runReply{Error: err.Error()}
	}
	log.Info("job run requested", "job", req.Name)
	return runReply{}
}

func respond(m *nats.Msg, v any, log *slog.Logger) {
	data, err := json.Marshal(v)
	if err == nil {
		err = m.Respond(data)
	}
	if err != nil {
		log.Error("jobs reply", "subject", m.Subject, "err", err)
	}
}
