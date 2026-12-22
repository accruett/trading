package backtest

import (
	"errors"
	"strings"
	"testing"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/strategy"
)

// TestExecuteBadRow: a saved row the strategy no longer accepts is refused
// before any query, with a reason the page can show.
func TestExecuteBadRow(t *testing.T) {
	h := &handler{strategyRegistry: newRegistry(t)}
	tests := []struct {
		name, strategy, params string
		want                   string // part of the error message
	}{
		{"strategy gone", "gone", `{}`, `unknown strategy "gone"`},
		{"params the strategy rejects", "macross", `{"Fast": 9, "Slow": 21}`, "direction must be long or short"},
		{"missing param", "macross", `{"Fast": 9, "Slow": 21, "Direction": "long", "StopPercent": 2}`, "Timeframe is missing"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := h.execute(t.Context(), db.Backtest{Strategy: tt.strategy, Params: []byte(tt.params)})
			if !errors.Is(err, errCannotRun) || !strings.Contains(err.Error(), tt.want) {
				t.Errorf("execute() = %v, want errCannotRun with %q", err, tt.want)
			}
		})
	}
}

func TestPnLPaise(t *testing.T) {
	tests := []struct {
		name        string
		side        strategy.Side
		entry, exit int64
		want        int64
	}{
		{"long gains", strategy.Long, 100, 130, 30},
		{"long loses", strategy.Long, 100, 90, -10},
		{"short gains", strategy.Short, 100, 90, 10},
		{"short loses", strategy.Short, 100, 130, -30},
		{"no change", strategy.Long, 100, 100, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := pnlPaise(tt.side, tt.entry, tt.exit); got != tt.want {
				t.Errorf("pnlPaise() = %d, want %d", got, tt.want)
			}
		})
	}
}
