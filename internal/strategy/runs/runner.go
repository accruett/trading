package runs

import (
	"log/slog"
	"runtime/debug"
	"time"

	"github.com/accruett/trading/internal/db"
)

// beatInterval is the time between two heartbeats of a run, so also how long
// a stopped run may go on.
const beatInterval = 15 * time.Second

// run is the life of one strategy run: it returns when the run is stopped,
// engine shuts down or the strategy panics.
func (m *Manager) run(row db.StrategyRun) {
	log := m.log.With("run_id", row.ID, "strategy", row.Strategy)
	defer func() {
		if p := recover(); p != nil {
			log.Error("strategy run panicked", "panic", p, "stack", string(debug.Stack()))
		}
	}()

	if !m.beat(row.ID, log) {
		return
	}
	log.Info("strategy run started")
	defer log.Info("strategy run ended")

	// Everything the run does happens in this one loop, so a strategy that
	// hangs stops the heartbeat too.
	beatTicker := time.NewTicker(beatInterval)
	defer beatTicker.Stop()
	for {
		select {
		case <-m.ctx.Done():
			return
		case <-beatTicker.C:
			if !m.beat(row.ID, log) {
				return
			}
		}
	}
}

// beat records that the run is alive and reports whether it should go on:
// false once it is stopped. A failed write is only logged, as the database
// may be back by the next beat.
func (m *Manager) beat(id int64, log *slog.Logger) bool {
	n, err := m.queries.BeatStrategyRun(m.ctx, id)
	if err != nil {
		log.Warn("strategy run heartbeat failed", "err", err)
		return true
	}
	return n > 0
}
