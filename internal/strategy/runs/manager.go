package runs

import (
	"context"
	"log/slog"
	"sync"

	"github.com/accruett/trading/internal/db"
)

// Manager keeps one goroutine per active strategy run.
type Manager struct {
	queries *db.Queries
	log     *slog.Logger
	ctx     context.Context // ends every run's goroutine
	cancel  context.CancelFunc
	wg      sync.WaitGroup
	mu      sync.Mutex
	running map[int64]bool // by run id
}

// NewManager returns a Manager with no runs. The caller defers its Stop.
func NewManager(queries *db.Queries, log *slog.Logger) *Manager {
	ctx, cancel := context.WithCancel(context.Background())
	return &Manager{queries: queries, log: log, ctx: ctx, cancel: cancel, running: make(map[int64]bool)}
}

// Start starts row's goroutine, unless it is already running.
func (m *Manager) Start(row db.StrategyRun) {
	m.mu.Lock()
	defer m.mu.Unlock()

	if m.running[row.ID] {
		return
	}

	m.running[row.ID] = true

	m.wg.Go(func() {
		defer m.remove(row.ID)
		m.run(row)
	})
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
