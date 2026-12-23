package backtest

import (
	"math"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/strategy"
)

// TestChargesPaise: a trade bought and sold at the same price.
func TestChargesPaise(t *testing.T) {
	tests := []struct {
		name     string
		value    int64 // of the buy, and of the sell
		intraday bool
		want     int64
	}{
		{"intraday, brokerage at its cap", 10_000_000, true, 8268},
		{"intraday, brokerage below its cap", 1_000_000, true, 1063},
		{"delivery", 10_000_000, false, 23782},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := chargesPaise(tt.value, tt.value, tt.intraday); got != tt.want {
				t.Errorf("chargesPaise() = %d, want %d", got, tt.want)
			}
		})
	}
}

// TestTradeResponsePnL: the P&L of a closed trade is after charges, which
// depend on its side and on whether it was held overnight.
func TestTradeResponsePnL(t *testing.T) {
	entered := time.Date(2026, 12, 4, 10, 0, 0, 0, config.IST)
	sameDay, nextSession := entered.Add(5*time.Hour), entered.AddDate(0, 0, 3)
	tests := []struct {
		name         string
		side         strategy.Side
		exitedAt     time.Time
		exit         int64 // from an entry at 100000, 100 shares
		charges, pnl int64
		percent      float64
	}{
		{"long intraday", strategy.Long, sameDay, 100000, 8268, -8268, -0.08268},
		{"long overnight", strategy.Long, nextSession, 100000, 23782, -23782, -0.23782},
		{"short gains when the price falls", strategy.Short, sameDay, 99000, 8261, 91739, 0.91739},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := newTradeResponse(db.ListBacktestTradesRow{
				Side: string(tt.side), Quantity: 100, EnteredAt: entered, EntryPricePaise: 100000,
				ExitedAt: &tt.exitedAt, ExitPricePaise: &tt.exit,
			})
			if got.ChargesPaise == nil || got.PnLPaise == nil || got.PnLPercent == nil {
				t.Fatalf("trade = %+v, want charges and a P&L", got)
			}
			if *got.ChargesPaise != tt.charges || *got.PnLPaise != tt.pnl {
				t.Errorf("charges %d, P&L %d, want %d and %d", *got.ChargesPaise, *got.PnLPaise, tt.charges, tt.pnl)
			}
			if math.Abs(*got.PnLPercent-tt.percent) > 1e-9 {
				t.Errorf("P&L percent = %v, want %v", *got.PnLPercent, tt.percent)
			}
		})
	}
}
