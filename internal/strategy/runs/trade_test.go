package runs

import (
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// TestPaperEntry: a trade fills at the newest price plus slippage, for as many
// whole shares as the amount buys, and is refused late in the day, without a
// recent price, or when the amount does not buy one share.
func TestPaperEntry(t *testing.T) {
	at := func(hour, minute, sec int) time.Time {
		return time.Date(2026, 12, 30, hour, minute, sec, 0, config.IST)
	}
	session, ok := calendar.SessionOn(at(12, 0, 0))
	if !ok {
		t.Fatal("no session on the test day")
	}
	last := func(startAt time.Time, closePaise int64) candle.Candle {
		return candle.Candle{InstrumentID: 7, StartAt: startAt, ClosePaise: closePaise}
	}
	tests := []struct {
		name         string
		side         strategy.Side
		amountPaise  int64
		last         candle.Candle
		now          time.Time
		wantPrice    int64
		wantQuantity int64
		wantErr      string
	}{
		{"long pays more", strategy.Long, 1000000, last(at(10, 5, 0), 100000), at(10, 5, 1), 100050, 9, ""},
		{"short gets less", strategy.Short, 1000000, last(at(10, 5, 0), 100000), at(10, 5, 1), 99950, 10, ""},
		{"exactly one share", strategy.Long, 100050, last(at(10, 5, 0), 100000), at(10, 5, 1), 100050, 1, ""},
		{"one paisa short of a share", strategy.Long, 100049, last(at(10, 5, 0), 100000), at(10, 5, 1), 0, 0, "amount per trade does not buy one share"},
		{"price of the previous minute", strategy.Long, 1000000, last(at(10, 4, 0), 100000), at(10, 5, 59), 100050, 9, ""},
		{"price too old", strategy.Long, 1000000, last(at(10, 4, 0), 100000), at(10, 6, 0), 0, 0, "no recent price"},
		{"no candle at all", strategy.Long, 1000000, candle.Candle{}, at(10, 5, 1), 0, 0, "no recent price"},
		{"candle without a price", strategy.Long, 1000000, last(at(10, 5, 0), 0), at(10, 5, 1), 0, 0, "no recent price"},
		{"last second for an entry", strategy.Long, 1000000, last(at(15, 14, 0), 100000), at(15, 14, 59), 100050, 9, ""},
		{"square-off time", strategy.Long, 1000000, last(at(15, 15, 0), 100000), at(15, 15, 0), 0, 0, "too close to the market close"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			slippageBps := int64(5)
			run := db.StrategyRun{ID: 3, AmountPerTradePaise: tt.amountPaise, SlippageBps: &slippageBps}
			signal := strategy.Signal{InstrumentID: 7, Action: strategy.Enter, Side: tt.side, StopPaise: 98000, Reason: "test entry"}

			got, err := paperEntry(run, signal, tt.last, session, tt.now)
			if tt.wantErr != "" {
				if err == nil || err.Error() != tt.wantErr {
					t.Errorf("error = %v, want %q", err, tt.wantErr)
				}
				return
			}
			if err != nil {
				t.Fatalf("error = %v, want none", err)
			}
			want := db.CreateStrategyRunTradeParams{
				StrategyRunID: 3, InstrumentID: 7, Side: string(tt.side), Quantity: tt.wantQuantity,
				SignalAt: tt.now, EnteredAt: tt.now, EntryPricePaise: tt.wantPrice,
				EntryReason: "test entry", StopPaise: 98000,
			}
			if got != want {
				t.Errorf("trade = %+v, want %+v", got, want)
			}
		})
	}
}

// TestStopHit: a long's stop is hit at or below it, a short's at or above it.
func TestStopHit(t *testing.T) {
	tests := []struct {
		name  string
		side  strategy.Side
		stop  int64
		price int64
		want  bool
	}{
		{"long above its stop", strategy.Long, 98000, 98001, false},
		{"long at its stop", strategy.Long, 98000, 98000, true},
		{"long below its stop", strategy.Long, 98000, 97000, true},
		{"short below its stop", strategy.Short, 102000, 101999, false},
		{"short at its stop", strategy.Short, 102000, 102000, true},
		{"short above its stop", strategy.Short, 102000, 103000, true},
		{"long without a stop", strategy.Long, 0, 1, false},
		{"short without a stop", strategy.Short, 0, 1, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			trade := db.StrategyRunTrade{Side: string(tt.side), StopPaise: tt.stop}
			if got := stopHit(trade, tt.price); got != tt.want {
				t.Errorf("stopHit = %v, want %v", got, tt.want)
			}
		})
	}
}

// TestCheckLimits: the trades opened today count towards the trades per day,
// closed or not, and the open ones, whatever their day, towards the amount.
func TestCheckLimits(t *testing.T) {
	now := time.Date(2026, 12, 30, 12, 0, 0, 0, config.IST)
	yesterday := now.AddDate(0, 0, -1)
	open := func(enteredAt time.Time) db.StrategyRunTrade {
		return db.StrategyRunTrade{EnteredAt: enteredAt, EntryPricePaise: 1000, Quantity: 10}
	}
	closed := func(enteredAt time.Time) db.StrategyRunTrade {
		trade := open(enteredAt)
		trade.ExitedAt = &now
		return trade
	}
	const tooMany, tooMuch = "max trades per day reached", "max total amount reached"
	tests := []struct {
		name       string
		maxTrades  int64
		totalPaise int64
		trades     []db.StrategyRunTrade
		wantErr    string
	}{
		{"first trade, exactly the amount", 1, 10000, nil, ""},
		{"first trade, a paisa over the amount", 1, 9999, nil, tooMuch},
		{"last trade of the day", 2, 100000, []db.StrategyRunTrade{closed(now)}, ""},
		{"closed trades count for the day", 1, 100000, []db.StrategyRunTrade{closed(now)}, tooMany},
		{"open trades count for the day", 1, 100000, []db.StrategyRunTrade{open(now)}, tooMany},
		{"yesterday's trades do not", 1, 100000, []db.StrategyRunTrade{open(yesterday), closed(yesterday)}, ""},
		{"closed trades free their amount", 9, 10000, []db.StrategyRunTrade{closed(now)}, ""},
		{"open trades fill the amount", 9, 20000, []db.StrategyRunTrade{open(now)}, ""},
		{"open trades use up the amount", 9, 19999, []db.StrategyRunTrade{open(now)}, tooMuch},
		{"yesterday's open trades too", 9, 19999, []db.StrategyRunTrade{open(yesterday)}, tooMuch},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			run := db.StrategyRun{MaxTradesPerDay: tt.maxTrades, MaxTotalAmountPaise: tt.totalPaise}
			entry := db.CreateStrategyRunTradeParams{EnteredAt: now, EntryPricePaise: 1000, Quantity: 10}
			got := ""
			if err := checkLimits(run, tt.trades, entry); err != nil {
				got = err.Error()
			}
			if got != tt.wantErr {
				t.Errorf("error = %q, want %q", got, tt.wantErr)
			}
		})
	}
}
