package backtest

import (
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
)

// closedTrade closed minute minutes after 10:00 with pnl, 10 of charges
// already taken off.
func closedTrade(minute int, pnl int64) tradeResponse {
	at := time.Date(2026, 12, 4, 10, minute, 0, 0, config.IST)
	charges := int64(10)
	return tradeResponse{ExitedAt: &at, PnLPaise: &pnl, ChargesPaise: &charges}
}

func TestNewStats(t *testing.T) {
	open := tradeResponse{}
	tests := []struct {
		name      string
		trades    []tradeResponse
		want      statsResponse // without the averages
		win, loss int64         // the averages; 0 for null
	}{
		{
			"wins and losses, listed out of order, one open",
			[]tradeResponse{closedTrade(4, 600), closedTrade(1, 500), open, closedTrade(3, -400), closedTrade(2, -300)},
			statsResponse{ClosedTrades: 4, OpenTrades: 1, PnLPaise: 400, ChargesPaise: 40, WinRatePercent: 50, MaxDrawdownPaise: 700},
			550, -350,
		},
		{
			"closing together is one step",
			[]tradeResponse{closedTrade(1, -300), closedTrade(1, 500)},
			statsResponse{ClosedTrades: 2, PnLPaise: 200, ChargesPaise: 20, WinRatePercent: 50},
			500, -300,
		},
		{
			"only wins",
			[]tradeResponse{closedTrade(1, 100), closedTrade(2, 300)},
			statsResponse{ClosedTrades: 2, PnLPaise: 400, ChargesPaise: 20, WinRatePercent: 100},
			200, 0,
		},
		{
			"only losses fall from 0",
			[]tradeResponse{closedTrade(1, -100), closedTrade(2, -300)},
			statsResponse{ClosedTrades: 2, PnLPaise: -400, ChargesPaise: 20, MaxDrawdownPaise: 400},
			0, -200,
		},
		{
			"zero is neither a win nor a loss",
			[]tradeResponse{closedTrade(1, 0)},
			statsResponse{ClosedTrades: 1, ChargesPaise: 10},
			0, 0,
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := newStats(tt.trades)
			if got == nil {
				t.Fatal("newStats() = nil, want stats")
			}
			for _, a := range []struct {
				name string
				got  *int64
				want int64
			}{{"win", got.AverageWinPaise, tt.win}, {"loss", got.AverageLossPaise, tt.loss}} {
				if (a.got == nil) != (a.want == 0) || a.got != nil && *a.got != a.want {
					t.Errorf("average %s = %v, want %d (0 for nil)", a.name, a.got, a.want)
				}
			}
			got.AverageWinPaise, got.AverageLossPaise = nil, nil // compared above
			if *got != tt.want {
				t.Errorf("newStats() = %+v, want %+v", *got, tt.want)
			}
		})
	}

	if got := newStats([]tradeResponse{open}); got != nil {
		t.Errorf("newStats() with none closed = %+v, want nil", got)
	}
}
