package backtest

import (
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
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

// TestCheckDay: a day runs only when every instrument is synced up to it and
// has a candle on it.
func TestCheckDay(t *testing.T) {
	day := time.Date(2026, 12, 4, 0, 0, 0, 0, config.IST)
	during, before := day.Add(15*time.Hour), day.Add(-9*time.Hour)
	rows := []db.Candle{{InstrumentID: 1}, {InstrumentID: 2}}
	tests := []struct {
		name  string
		syncs []db.ListCandleSyncsRow
		want  string // part of the error; "" for none
	}{
		{"all there", []db.ListCandleSyncsRow{{ID: 1, Tradingsymbol: "AAA", SyncedTo: &during}, {ID: 2, Tradingsymbol: "BBB", SyncedTo: &during}}, ""},
		{"never synced, and only up to the day before", []db.ListCandleSyncsRow{{ID: 1, Tradingsymbol: "AAA"}, {ID: 2, Tradingsymbol: "BBB", SyncedTo: &before}}, "AAA, BBB are not synced up to 2026-12-04"},
		{"synced without a candle", []db.ListCandleSyncsRow{{ID: 1, Tradingsymbol: "AAA", SyncedTo: &during}, {ID: 3, Tradingsymbol: "CCC", SyncedTo: &during}}, "no 1m candles of CCC on 2026-12-04"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			err := checkDay(day, tt.syncs, rows)
			if tt.want == "" && err != nil || tt.want != "" && (err == nil || !strings.Contains(err.Error(), tt.want)) {
				t.Errorf("checkDay() = %v, want %q", err, tt.want)
			}
		})
	}
}

// TestStop: when a 1m candle hits a trade's stop, and at which price the trade
// then closes.
func TestStop(t *testing.T) {
	tests := []struct {
		name            string
		side            strategy.Side
		stop            int64
		open, high, low int64
		wantHit         bool
		wantFill        int64 // only when hit
	}{
		{"long above the stop", strategy.Long, 980, 990, 1000, 981, false, 0},
		{"long touches it", strategy.Long, 980, 990, 1000, 980, true, 980},
		{"long falls through it", strategy.Long, 980, 990, 1000, 975, true, 980},
		{"long opens below it", strategy.Long, 980, 950, 990, 940, true, 950},
		{"long without a stop", strategy.Long, 0, 990, 1000, 975, false, 0},
		{"short below the stop", strategy.Short, 1020, 1010, 1019, 1000, false, 0},
		{"short touches it", strategy.Short, 1020, 1010, 1020, 1000, true, 1020},
		{"short rises through it", strategy.Short, 1020, 1010, 1025, 1000, true, 1020},
		{"short opens above it", strategy.Short, 1020, 1050, 1060, 1010, true, 1050},
		{"short without a stop", strategy.Short, 0, 1010, 1025, 1000, false, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			tr := &trade{entry: strategy.Signal{Side: tt.side, StopPaise: tt.stop}}
			row := db.Candle{OpenPaise: tt.open, HighPaise: tt.high, LowPaise: tt.low}
			if got := stopHit(tr, row); got != tt.wantHit {
				t.Fatalf("stopHit() = %v, want %v", got, tt.wantHit)
			}
			if !tt.wantHit {
				return
			}
			if got := stopFillPaise(tr, row); got != tt.wantFill {
				t.Errorf("stopFillPaise() = %d, want %d", got, tt.wantFill)
			}
		})
	}
}

func TestFillPaise(t *testing.T) {
	tests := []struct {
		name       string
		price, bps int64
		buy        bool
		want       int64
	}{
		{"buy pays more", 100000, 5, true, 100050},
		{"sell gets less", 100000, 5, false, 99950},
		{"a fraction rounds against the buyer", 100100, 5, true, 100151}, // 50.05
		{"and against the seller", 100100, 5, false, 100049},
		{"none", 100100, 0, true, 100100},
		{"a sell never gets nothing", 1, 5, false, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := fillPaise(tt.price, tt.bps, tt.buy); got != tt.want {
				t.Errorf("fillPaise() = %d, want %d", got, tt.want)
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
