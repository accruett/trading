package backtest

import (
	"maps"
	"slices"
)

// statsResponse is the API shape of how a run did: its closed trades, after
// charges.
type statsResponse struct {
	ClosedTrades     int64   `json:"closed_trades"`
	OpenTrades       int64   `json:"open_trades"` // in none of the other numbers
	PnLPaise         int64   `json:"pnl_paise"`
	ChargesPaise     int64   `json:"charges_paise"`
	WinRatePercent   float64 `json:"win_rate_percent"`   // closed trades with a profit
	AverageWinPaise  *int64  `json:"average_win_paise"`  // null without a win
	AverageLossPaise *int64  `json:"average_loss_paise"` // below 0; null without a loss
	MaxDrawdownPaise int64   `json:"max_drawdown_paise"` // 0 or more
}

// newStats sums up trades; nil when none has closed.
func newStats(trades []tradeResponse) *statsResponse {
	var s statsResponse
	var wins, winPaise, losses, lossPaise int64
	for _, t := range trades {
		if t.ExitedAt == nil || t.PnLPaise == nil || t.ChargesPaise == nil {
			s.OpenTrades++
			continue
		}
		pnl := *t.PnLPaise
		s.ClosedTrades++
		s.PnLPaise += pnl
		s.ChargesPaise += *t.ChargesPaise
		switch {
		case pnl > 0:
			wins++
			winPaise += pnl
		case pnl < 0:
			losses++
			lossPaise += pnl
		}
	}
	if s.ClosedTrades == 0 {
		return nil
	}

	s.WinRatePercent = float64(wins) / float64(s.ClosedTrades) * 100
	if wins > 0 {
		average := winPaise / wins
		s.AverageWinPaise = &average
	}
	if losses > 0 {
		average := lossPaise / losses
		s.AverageLossPaise = &average
	}
	s.MaxDrawdownPaise = maxDrawdownPaise(trades)
	return &s
}

// maxDrawdownPaise is the biggest fall of the running P&L from its highest
// point, adding the closed trades in the order they closed. Those of the same
// minute are one step, as their order says nothing.
func maxDrawdownPaise(trades []tradeResponse) int64 {
	byExit := make(map[int64]int64) // P&L by exit time, in Unix seconds
	for _, t := range trades {
		if t.ExitedAt != nil && t.PnLPaise != nil {
			byExit[t.ExitedAt.Unix()] += *t.PnLPaise
		}
	}

	var running, peak, worst int64
	for _, at := range slices.Sorted(maps.Keys(byExit)) {
		running += byExit[at]
		peak = max(peak, running)
		worst = max(worst, peak-running)
	}
	return worst
}
