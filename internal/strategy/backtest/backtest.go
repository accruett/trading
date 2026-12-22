// Package backtest serves the API for backtests: it lists the strategies one
// can use, saves a backtest's settings (strategy, params, instruments and
// days) and runs it, which replays the stored 1m candles to the strategy
// minute by minute and saves its entries.
package backtest

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// errCannotRun marks an execute error whose reason the user can act on, so run
// sends its text to the page.
var errCannotRun = errors.New("this backtest cannot run")

// entry is one entry signal of a run, with when it came and the price then.
type entry struct {
	signal     strategy.Signal
	at         time.Time
	pricePaise int64
}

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

	var entries []entry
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

		lastPrice := make(map[int64]int64) // newest 1m close of the day, by instrument
		next := 0                          // first row not replayed yet
		for minute := session.OpenAt; minute.Before(session.CloseAt); minute = minute.Add(time.Minute) {
			// loop on rows for each each instrument upto `minute`
			for ; next < len(rows) && !rows[next].StartAt.After(minute); next++ {
				lastPrice[rows[next].InstrumentID] = rows[next].ClosePaise
				for tf := range tfs {
					cache.AddMinute(session, tf, toCandle(rows[next]))
				}
			}

			now := minute.Add(time.Minute) // the minute's candles are complete only at its end
			for _, signal := range s.In(now) {
				price, ok := lastPrice[signal.InstrumentID]
				if !ok { // not traded yet today
					continue
				}
				entries = append(entries, entry{signal: signal, at: now, pricePaise: price})
			}
		}

		if _, ok := tfs[candle.TF1d]; ok {
			if err := setOfficialDay(ctx, h.queries, cache, b.InstrumentIds, day); err != nil {
				return err
			}
		}
	}

	return h.saveEntries(ctx, b.ID, entries)
}

// saveEntries replaces the saved entries of a backtest with entries.
func (h *handler) saveEntries(ctx context.Context, backtestID int64, entries []entry) error {
	rows := make([]db.InsertBacktestEntriesParams, 0, len(entries))
	for _, e := range entries {
		rows = append(rows, db.InsertBacktestEntriesParams{
			BacktestID:   backtestID,
			InstrumentID: e.signal.InstrumentID,
			Side:         string(e.signal.Side),
			EnteredAt:    e.at,
			PricePaise:   e.pricePaise,
			Reason:       e.signal.Reason,
		})
	}

	return pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.DeleteBacktestEntries(ctx, backtestID); err != nil {
			return err
		}
		_, err := q.InsertBacktestEntries(ctx, rows)
		return err
	})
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
