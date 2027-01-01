package runs

import (
	"context"
	"log/slog"
	"sync"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
)

// dbTimeout limits each query of a run, so a hung Postgres cannot block its loop.
const dbTimeout = 2 * time.Second

// Manager keeps one goroutine per active strategy run.
type Manager struct {
	queries *db.Queries
	cache   *candle.Cache // gives paper trades their prices
	log     *slog.Logger
	ctx     context.Context // ends every run's goroutine
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	mu      sync.Mutex
	running map[int64]bool // by run id
}

// NewManager returns a Manager with no runs, whose paper trades fill at the
// prices in cache. The caller defers its Stop.
func NewManager(queries *db.Queries, cache *candle.Cache, log *slog.Logger) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{queries: queries, cache: cache, log: log, ctx: ctx, cancel: cancel, running: make(map[int64]bool)}
}

// Start starts r's goroutine, unless it is already running.
func (m *Manager) Start(r ActiveRun) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.running[r.Row.ID] {
		return
	}

	m.running[r.Row.ID] = true

	m.wg.Go(func() {
		defer m.remove(r.Row.ID)
		m.run(r)
	})
}

// isRunning reports whether the run has a goroutine.
func (m *Manager) isRunning(id int64) bool {
	m.mu.Lock()
	defer m.mu.Unlock()

	return m.running[id]
}

// remove forgets a run whose goroutine has ended, so Start can start it again.
func (m *Manager) remove(id int64) {
	m.mu.Lock()
	defer m.mu.Unlock()

	delete(m.running, id)
}

// Stop ends every run and waits for their goroutines. Call it after the
// scheduler has stopped, so no new run starts meanwhile.
func (m *Manager) Stop() {
	m.cancel()
	m.wg.Wait()
}
