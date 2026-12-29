package runs

import (
	"maps"
	"slices"
	"testing"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// needsStrategy only says how many candles it needs.
type needsStrategy map[candle.TimeFrame]int

func (needsStrategy) In(time.Time) []strategy.Signal                      { return nil }
func (needsStrategy) Out(time.Time, []int64) []strategy.Signal            { return nil }
func (s needsStrategy) GetBackdatedCandleCount() map[candle.TimeFrame]int { return s }

// TestCandlesNeeded: the largest count of each timeframe wins, whichever run
// comes first, plus one for a forming candle; instruments are listed once.
func TestCandlesNeeded(t *testing.T) {
	run := func(needs needsStrategy, ids ...int64) ActiveRun {
		return ActiveRun{Row: db.StrategyRun{InstrumentIds: ids}, Strategy: needs}
	}
	counts, ids := CandlesNeeded([]ActiveRun{
		run(needsStrategy{candle.TF5m: 23, candle.TF1d: 50}, 7, 9),
		run(needsStrategy{candle.TF5m: 51, candle.TF1d: 10}, 3, 7),
	})
	if want := (map[candle.TimeFrame]int{candle.TF5m: 52, candle.TF1d: 51}); !maps.Equal(counts, want) {
		t.Errorf("counts = %v, want %v", counts, want)
	}
	if want := []int64{3, 7, 9}; !slices.Equal(ids, want) {
		t.Errorf("instrument ids = %v, want %v", ids, want)
	}

	if counts, ids := CandlesNeeded(nil); len(counts) != 0 || len(ids) != 0 {
		t.Errorf("without runs = %v, %v, want nothing", counts, ids)
	}
}
