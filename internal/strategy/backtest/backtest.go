// Package backtest serves the API for backtests: it lists the strategies one
// can use, saves a backtest's settings (strategy, params, instruments and
// days) and starts a run, which replays the stored 1m candles to the strategy
// minute by minute. Its entries are not saved yet.
package backtest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/candle"
)

// errNotBuilt is what execute returns until it saves the strategy's entries.
var errNotBuilt = errors.New("running a backtest is not built yet")

// errCannotRun marks an execute error whose reason the user can act on, so run
// sends its text to the page.
var errCannotRun = errors.New("this backtest cannot run")

// execute runs the saved backtest b and returns when it has finished. ctx
// ends when the browser closes the request.
func (h *handler) execute(ctx context.Context, b db.Backtest) error {
	cache := candle.NewCache()

	s, err := h.buildStrategy(b.Strategy, b.Params, b.InstrumentIds, cache)
	if err != nil {
		return fmt.Errorf("%w: %w", errCannotRun, err)
	}

	tfs := s.GetBackdatedCandleCount()
	if err := warmUpCache(ctx, h.queries, cache, tfs, b); err != nil {
		return err
	}

	lastDay := calendar.DayStart(b.ToDate)
	for day := calendar.DayStart(b.FromDate); !day.After(lastDay); day = day.AddDate(0, 0, 1) {
		if err := ctx.Err(); err != nil {
			return err
		}

		if !calendar.HasData(day) {
			return fmt.Errorf("%w: no holiday list for %d", errCannotRun, day.Year())
		}

		session, ok := calendar.SessionOn(day)
		if !ok { // weekend or holiday
			continue
		}

		rows, err := h.queries.ListCandlesBetween(ctx, db.ListCandlesBetweenParams{
			InstrumentIds: b.InstrumentIds,
			Timeframe:     candle.TF1m.String(),
			FromTime:      session.OpenAt,
			ToTime:        session.CloseAt,
		})
		if err != nil {
			return err
		}
		if len(rows) == 0 {
			return fmt.Errorf("%w: no 1m candles on %s", errCannotRun, day.Format(time.DateOnly))
		}

		next := 0 // first row not replayed yet
		for minute := session.OpenAt; minute.Before(session.CloseAt); minute = minute.Add(time.Minute) {
			for ; next < len(rows) && !rows[next].StartAt.After(minute); next++ {
				for tf := range tfs {
					cache.AddMinute(session, tf, toCandle(rows[next]))
				}
			}
			s.In(minute.Add(time.Minute)) // the minute's candles are complete only at its end
		}

		if _, ok := tfs[candle.TF1d]; ok {
			if err := setOfficialDay(ctx, h.queries, cache, b.InstrumentIds, day); err != nil {
				return err
			}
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
			cache.Set(candle.Message{TimeFrame: tf, Candle: toCandle(r)})
		}
	}

	return nil
}

// setOfficialDay replaces day's 1d candles built from 1m ones with the stored
// ones: the exchange's official close is not the last trade.
func setOfficialDay(ctx context.Context, queries *db.Queries, cache *candle.Cache, instrumentIDs []int64, day time.Time) error {
	rows, err := queries.ListCandlesBetween(ctx, db.ListCandlesBetweenParams{
		InstrumentIds: instrumentIDs,
		Timeframe:     candle.TF1d.String(),
		FromTime:      day,
		ToTime:        day.AddDate(0, 0, 1),
	})
	if err != nil {
		return err
	}

	for _, r := range rows {
		cache.Set(candle.Message{TimeFrame: candle.TF1d, Candle: toCandle(r)})
	}

	return nil
}

// toCandle is r without its timeframe.
func toCandle(r db.Candle) candle.Candle {
	return candle.Candle{
		InstrumentID: r.InstrumentID,
		StartAt:      r.StartAt,
		OpenPaise:    r.OpenPaise,
		HighPaise:    r.HighPaise,
		LowPaise:     r.LowPaise,
		ClosePaise:   r.ClosePaise,
		Volume:       r.Volume,
	}
}
