package backtest

import (
	"math"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/strategy"
)

// TestTradeResponsePnL: a closed trade gets charges, a P&L and its percent of
// the entry value; an open one gets none.
func TestTradeResponsePnL(t *testing.T) {
	entered := time.Date(2026, 12, 4, 10, 0, 0, 0, config.IST)
	exited, exit := entered.Add(5*time.Hour), int64(99000)
	row := db.ListBacktestTradesRow{
		Side: string(strategy.Short), Quantity: 100, EnteredAt: entered, EntryPricePaise: 100000,
	}
	if got := newTradeResponse(row); got.ChargesPaise != nil || got.PnLPaise != nil || got.PnLPercent != nil {
		t.Errorf("open trade = %+v, want no charges and no P&L", got)
	}

	row.ExitedAt, row.ExitPricePaise = &exited, &exit
	got := newTradeResponse(row)
	if got.ChargesPaise == nil || got.PnLPaise == nil || got.PnLPercent == nil {
		t.Fatalf("trade = %+v, want charges and a P&L", got)
	}
	if *got.ChargesPaise != 8261 || *got.PnLPaise != 91739 || math.Abs(*got.PnLPercent-0.91739) > 1e-9 {
		t.Errorf("charges %d, P&L %d (%v%%), want 8261 and 91739 (0.91739%%)",
			*got.ChargesPaise, *got.PnLPaise, *got.PnLPercent)
	}
}
