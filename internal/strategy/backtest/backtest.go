// Package backtest serves the API for backtests: it lists the strategies one
// can use, saves a backtest's settings (strategy, params, instruments and
// days) and starts a run. The run itself is not built yet.
package backtest

import (
	"context"
	"errors"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/candle"
)

// errNotBuilt is what execute returns until its loop runs the strategy.
var errNotBuilt = errors.New("running a backtest is not built yet")

// execute runs the saved backtest b and returns when it has finished. ctx
// ends when the browser closes the request.
func (h *handler) execute(ctx context.Context, b db.Backtest) error {
	cache := candle.NewCache()

	s, err := h.strategyRegistry.BuildStrategy(b.Strategy, b.Params, b.InstrumentIds, cache)
	if err != nil {
		return err
	}

	if err := warmUpCache(ctx, h.queries, cache, s.GetBackdatedCandleCount(), b); err != nil {
		return err
	}

	for t := b.FromDate; t.Before(b.ToDate.AddDate(0, 0, 1)); t = t.Add(time.Minute) {
		select {
		case <-ctx.Done():
			return ctx.Err()
		default:
			// run test
		}
	}

	return errNotBuilt
}

func warmUpCache(ctx context.Context, queries *db.Queries, cache *candle.Cache, tfs map[candle.TimeFrame]int, b db.Backtest) error {
	for tf, count := range tfs {
		rows, err := queries.ListCandlesBefore(ctx, db.ListCandlesBeforeParams{
			InstrumentIds: b.InstrumentIds,
			Timeframe:     tf.String(),
			Before:        calendar.DayStart(b.FromDate),
			PerInstrument: int64(count),
		})
		if err != nil {
			return err
		}

		for _, r := range rows {
			cache.Set(candle.Message{TimeFrame: tf,
				InstrumentID: r.InstrumentID,
				StartAt:      r.StartAt,
				OpenPaise:    r.OpenPaise,
				HighPaise:    r.HighPaise,
				LowPaise:     r.LowPaise,
				ClosePaise:   r.ClosePaise,
				Volume:       r.Volume,
			})
		}
	}

	return nil
}
