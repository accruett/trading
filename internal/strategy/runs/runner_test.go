package runs

import (
	"bytes"
	"log/slog"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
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
	m := NewManager(nil, candle.NewCache(), slog.New(slog.DiscardHandler))
	defer m.Stop()

	m.Start(ActiveRun{Row: db.StrategyRun{ID: 1}})
	m.wg.Wait()
	if len(m.running) != 0 {
		t.Errorf("running = %v after a panic, want none", m.running)
	}
}

// signalStrategy gives one entry signal on every call and records the calls,
// with the trades of the last one.
type signalStrategy struct {
	calls  []time.Time
	trades []strategy.Trade
}

func (s *signalStrategy) In(now time.Time, trades []strategy.Trade) []strategy.Signal {
	s.calls = append(s.calls, now)
	s.trades = trades
	return []strategy.Signal{{InstrumentID: 7, Action: strategy.Enter, Side: strategy.Long, StopPaise: 9800, Reason: "test entry"}}
}
func (*signalStrategy) Out(time.Time, []strategy.Trade) []strategy.Signal { return nil }
func (*signalStrategy) GetBackdatedCandleCount() map[candle.TimeFrame]int { return nil }

// TestCallStrategy: the strategy is called with the exact time, mid-minute
// too, from the open until just before the close and only on trading days;
// its signals are taken as entries. The empty cache has no price, so each is
// refused before it reaches the nil queries.
func TestCallStrategy(t *testing.T) {
	at := func(day, hour, minute, sec int) time.Time {
		return time.Date(2026, 12, day, hour, minute, sec, 0, config.IST)
	}
	tests := []struct {
		name string
		now  time.Time
		want bool
	}{
		{"before the open", at(30, 9, 14, 59), false},
		{"at the open", at(30, 9, 15, 0), true},
		{"mid-minute", at(30, 11, 2, 37), true},
		{"last second", at(30, 15, 29, 59), true},
		{"at the close", at(30, 15, 30, 0), false},
		{"holiday", at(25, 11, 0, 0), false},
		{"Sunday", at(27, 11, 0, 0), false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s := &signalStrategy{}
			var logged bytes.Buffer
			m := NewManager(nil, candle.NewCache(), slog.New(slog.DiscardHandler))
			defer m.Stop()
			m.callStrategy(&ActiveRun{Strategy: s}, tt.now, slog.New(slog.NewTextHandler(&logged, nil)))

			if !tt.want {
				if len(s.calls) != 0 || logged.Len() != 0 {
					t.Errorf("calls = %v, log = %q, want nothing", s.calls, logged.String())
				}
				return
			}
			if len(s.calls) != 1 || !s.calls[0].Equal(tt.now) {
				t.Errorf("calls = %v, want one at %v", s.calls, tt.now)
			}
			if !strings.Contains(logged.String(), "entry refused") || !strings.Contains(logged.String(), "instrument_id=7") {
				t.Errorf("log = %q, want the entry of instrument 7 refused", logged.String())
			}
		})
	}
}

// TestCallStrategyTrades: the strategy gets the run's open trades, whatever
// their day, and those closed today.
func TestCallStrategyTrades(t *testing.T) {
	now := time.Date(2026, 12, 30, 10, 0, 0, 0, config.IST)
	yesterday := now.AddDate(0, 0, -1)
	price := int64(10100)
	row := func(id int64, exitedAt *time.Time) db.StrategyRunTrade {
		trade := db.StrategyRunTrade{InstrumentID: id, Side: "short", SignalAt: yesterday, EnteredAt: yesterday.Add(time.Second), EntryPricePaise: 10000}
		if exitedAt != nil {
			trade.ExitedAt, trade.ExitPricePaise = exitedAt, &price
		}
		return trade
	}
	s := &signalStrategy{}
	m := NewManager(nil, candle.NewCache(), slog.New(slog.DiscardHandler))
	defer m.Stop()
	m.callStrategy(&ActiveRun{Strategy: s, trades: []db.StrategyRunTrade{
		row(1, &yesterday), row(2, &now), row(3, nil),
	}}, now, slog.New(slog.DiscardHandler))

	want := []strategy.Trade{
		{InstrumentID: 2, Side: strategy.Short, SignalAt: yesterday, EntryPricePaise: 10000, ExitedAt: now, ExitPricePaise: price},
		{InstrumentID: 3, Side: strategy.Short, SignalAt: yesterday, EntryPricePaise: 10000},
	}
	if !slices.Equal(s.trades, want) {
		t.Errorf("trades = %+v, want %+v", s.trades, want)
	}
	for i, open := range []bool{false, true} {
		if len(s.trades) == 2 && s.trades[i].IsOpen() != open {
			t.Errorf("trade %d: IsOpen() = %v, want %v", i, !open, open)
		}
	}
}
