// Package backtest serves the API for backtests: it lists the strategies one
// can use, saves a backtest's settings (strategy, params, instruments and
// days) and runs it, which replays the stored 1m candles to the strategy
// minute by minute and saves its trades.
package backtest

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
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

// trade is one position of a run, from its entry to its exit. A trade still
// open when the run ends has a zero exitAt.
type trade struct {
	entry           strategy.Signal
	entryAt         time.Time
	entryPricePaise int64
	exit            strategy.Signal
	exitAt          time.Time
	exitPricePaise  int64
}

// pnlPaise is the profit or loss per share of a closed trade, before costs: a
// long gains when the price rises, a short when it falls.
func pnlPaise(side strategy.Side, entryPaise, exitPaise int64) int64 {
	if side == strategy.Short {
		return entryPaise - exitPaise
	}
	return exitPaise - entryPaise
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

	var trades []*trade
	open := make(map[int64]*trade) // by instrument; stays open overnight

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

			for _, signal := range s.Out(now, slices.Collect(maps.Keys(open))) {
				t, isOpen := open[signal.InstrumentID]
				price, traded := lastPrice[signal.InstrumentID]
				if !isOpen || !traded || signal.Side != t.entry.Side {
					continue
				}
				t.exit, t.exitAt, t.exitPricePaise = signal, now, price
				delete(open, signal.InstrumentID)
			}

			for _, signal := range s.In(now) {
				_, isOpen := open[signal.InstrumentID]
				price, traded := lastPrice[signal.InstrumentID]
				if isOpen || !traded { // traded: has a price today
					continue
				}
				t := &trade{entry: signal, entryAt: now, entryPricePaise: price}
				trades = append(trades, t)
				open[signal.InstrumentID] = t
			}

		}

		if _, ok := tfs[candle.TF1d]; ok {
			if err := setOfficialDay(ctx, h.queries, cache, b.InstrumentIds, day); err != nil {
				return err
			}
		}
	}

	return h.saveTrades(ctx, b.ID, trades)
}

// saveTrades replaces the saved trades of a backtest with trades.
func (h *handler) saveTrades(ctx context.Context, backtestID int64, trades []*trade) error {
	rows := make([]db.InsertBacktestTradesParams, 0, len(trades))
	for _, t := range trades {
		row := db.InsertBacktestTradesParams{
			BacktestID:      backtestID,
			InstrumentID:    t.entry.InstrumentID,
			Side:            string(t.entry.Side),
			EnteredAt:       t.entryAt,
			EntryPricePaise: t.entryPricePaise,
			EntryReason:     t.entry.Reason,
		}
		if !t.exitAt.IsZero() { // else still open: the exit columns stay NULL
			row.ExitedAt = &t.exitAt
			row.ExitPricePaise = &t.exitPricePaise
			row.ExitReason = &t.exit.Reason
		}
		rows = append(rows, row)
	}

	return pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.DeleteBacktestTrades(ctx, backtestID); err != nil {
			return err
		}
		_, err := q.InsertBacktestTrades(ctx, rows)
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
