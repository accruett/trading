package runs

import (
	"context"
	"log/slog"
	"runtime/debug"
	"slices"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
)

// beatInterval is the time between two heartbeats of a run, so also how long
// a stopped run may go on.
const beatInterval = 15 * time.Second

// callInterval is the time between two calls of a run's strategy. The strategy
// decides whether to act on a call.
const callInterval = time.Second

// run is the life of one strategy run: it returns when the run is stopped,
// engine shuts down or the strategy panics.
func (m *Manager) run(r ActiveRun) {
	row := r.Row
	log := m.log.With("run_id", row.ID, "strategy", row.Strategy)
	defer func() {
		if p := recover(); p != nil {
			log.Error("strategy run panicked", "panic", p, "stack", string(debug.Stack()))
		}
	}()

	if !m.beat(row.ID, log) {
		return
	}

	if err := m.loadTrades(&r, time.Now()); err != nil {
		// The strategy-runs job starts the run again.
		log.Error("load trades failed", "err", err)
		return
	}

	log.Info("strategy run started")
	defer log.Info("strategy run ended")

	// Everything the run does happens in this one loop, so a strategy that
	// hangs stops the heartbeat too.
	beatTicker := time.NewTicker(beatInterval)
	defer beatTicker.Stop()

	callTicker := time.NewTicker(callInterval)
	defer callTicker.Stop()

	for {
		select {
		case <-m.ctx.Done():
			return
		case <-beatTicker.C:
			if !m.beat(row.ID, log) {
				return
			}
			// A write that timed out may be saved later than the load after it.
			r.stale = true
		case <-callTicker.C:
			// Not the ticker's own time: that is old if the loop was blocked.
			m.callStrategy(&r, time.Now(), log)
		}
	}
}

// beat records that the run is alive and reports whether it should go on:
// false once it is stopped. A failed write is only logged, as the database
// may be back by the next beat.
func (m *Manager) beat(id int64, log *slog.Logger) bool {
	ctx, cancel := context.WithTimeout(m.ctx, dbTimeout)
	defer cancel()

	n, err := m.queries.BeatStrategyRun(ctx, id)
	if err != nil {
		log.Warn("strategy run heartbeat failed", "err", err)
		return true
	}
	return n > 0
}

// callStrategy asks r's strategy for its signals at now, and closes and opens
// trades by them, after closing those that reached their stop and the shorts due
// for square-off. It does nothing outside market hours.
func (m *Manager) callStrategy(r *ActiveRun, now time.Time, log *slog.Logger) {
	session, ok := calendar.SessionOn(now)
	if !ok || now.Before(session.OpenAt) || !now.Before(session.CloseAt) {
		return
	}

	// After a failed write, and after each heartbeat: see what Postgres has first.
	if r.stale {
		if err := m.loadTrades(r, now); err != nil {
			log.Error("load trades failed", "err", err)
			return
		}
	}

	// A run goes on for days: forget the trades closed before today.
	today := calendar.DayStart(now)
	r.trades = slices.DeleteFunc(r.trades, func(t db.StrategyRunTrade) bool {
		return t.ExitedAt != nil && t.ExitedAt.Before(today)
	})

	// Stops and the square-off first, so the strategy sees those trades as closed.
	m.checkStops(r, now, log)
	m.squareOff(r, session, now, log)

	// Exits next, so an instrument can close a trade and open the next in one call.
	for _, signal := range r.Strategy.Out(now, strategyTrades(r.trades)) {
		m.exit(r, signal, now, log.With("instrument_id", signal.InstrumentID))
	}

	for _, signal := range r.Strategy.In(now, strategyTrades(r.trades)) {
		m.enter(r, signal, session, now, log.With("instrument_id", signal.InstrumentID))
	}
}
