// Package backtest serves the API for backtests: it lists the strategies one
// can use, saves a backtest's settings (strategy, params, instruments and
// days) and starts a run. The run itself is not built yet.
package backtest

import (
	"context"
	"errors"

	"github.com/accruett/trading/internal/db"
)

// errNotBuilt is what execute returns until running a backtest is built.
var errNotBuilt = errors.New("running a backtest is not built yet")

// execute runs the saved backtest b and returns when it has finished. ctx
// ends when the browser closes the request.
func (h *handler) execute(_ context.Context, _ db.Backtest) error {
	// TODO: load b's candles, run the strategy over them, save the entries
	return errNotBuilt
}
