// Package strategy defines what a trading strategy is: it reads candles and
// gives entry and exit signals; its caller says which positions are open.
// The runner may call a strategy at any time and passes the current time, so
// the newest candle of a series may still be forming; candle.Forming tells. A
// strategy never places orders, reads the clock itself or touches the
// database, so the same code runs in backtests, paper trading and live trading.
package strategy

import (
	"time"

	"github.com/accruett/trading/internal/market/candle"
)

// Strategy is one trading strategy.
type Strategy interface {
	// In returns the entry signals at now.
	In(now time.Time) []Signal
	// Out returns the exit signals at now for instrumentIDs, the instruments
	// with an open position.
	Out(now time.Time, instrumentIDs []int64) []Signal
	// GetBackdatedCandleCount returns how many closed candles the strategy
	// needs, per timeframe, before it can give its first signal.
	GetBackdatedCandleCount() map[candle.TimeFrame]int
}

// Action says whether a signal opens or closes a position.
type Action string

// Actions a signal can carry.
const (
	Enter Action = "enter"
	Exit  Action = "exit"
)

// Side is the direction of a position.
type Side string

// Sides a position can take.
const (
	Long  Side = "long"
	Short Side = "short"
)

// Signal is a strategy's intent to enter or exit one instrument. Sizing, risk
// checks and orders happen outside the strategy.
type Signal struct {
	InstrumentID int64
	Action       Action
	Side         Side
	StopPaise    int64 // protective stop, required on Enter
	Reason       string
}

// SquareOffBefore is how long before the close open shorts are bought back and
// new trades stop: 15:15 on a normal day. A cash short must end the same day,
// and Zerodha closes the ones still open at 15:25.
const SquareOffBefore = 15 * time.Minute
