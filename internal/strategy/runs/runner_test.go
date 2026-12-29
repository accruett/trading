package runs

import (
	"log/slog"
	"testing"
	"time"

	"github.com/accruett/trading/internal/db"
)

func TestStatus(t *testing.T) {
	now := time.Date(2026, 12, 29, 10, 0, 0, 0, time.UTC)
	ago := func(d time.Duration) *time.Time {
		at := now.Add(-d)
		return &at
	}
	tests := []struct {
		name string
		row  db.StrategyRun
		want string
	}{
		{"no heartbeat yet", db.StrategyRun{}, "starting"},
		{"fresh heartbeat", db.StrategyRun{LastHeartbeatAt: ago(44 * time.Second)}, "running"},
		{"three beats missed", db.StrategyRun{LastHeartbeatAt: ago(45 * time.Second)}, "not_responding"},
		{"stopped a moment ago", db.StrategyRun{LastHeartbeatAt: ago(time.Second), StoppedAt: ago(0)}, "stopped"},
		{"stopped before it started", db.StrategyRun{StoppedAt: ago(0)}, "stopped"},
	}
	for _, tt := range tests {
		if got := status(tt.row, now); got != tt.want {
			t.Errorf("%s: status = %q, want %q", tt.name, got, tt.want)
		}
	}
}

// TestRunPanic: a panic ends only its own run, which can then start again.
// The nil queries make the first heartbeat panic.
func TestRunPanic(t *testing.T) {
	m := NewManager(nil, slog.New(slog.DiscardHandler))
	defer m.Stop()

	m.Start(db.StrategyRun{ID: 1})
	m.wg.Wait()
	if len(m.running) != 0 {
		t.Errorf("running = %v after a panic, want none", m.running)
	}
}
