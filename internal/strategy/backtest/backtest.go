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
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// errCannotRun marks an execute error whose reason the user can act on, so run
// sends its text to the page.
var errCannotRun = errors.New("this backtest cannot run")

// squareOffBefore is how long before the close open shorts are bought back and
// new trades stop: 15:15 on a normal day. A cash short must end the same day,
// and Zerodha closes the ones still open at 15:25.
const squareOffBefore = 15 * time.Minute

// trade is one position of a run, from its entry to its exit. A trade still
// open when the run ends has a zero exitAt.
type trade struct {
	entry           strategy.Signal
	entryAt         time.Time
	entryPricePaise int64
	quantity        int64 // whole shares
	exit            strategy.Signal
	exitAt          time.Time
	exitPricePaise  int64
}

// pnlPaise is the profit or loss per share of a closed trade, before charges: a
// long gains when the price rises, a short when it falls.
func pnlPaise(side strategy.Side, entryPaise, exitPaise int64) int64 {
	if side == strategy.Short {
		return entryPaise - exitPaise
	}
	return exitPaise - entryPaise
}

// fillPaise is the price an order really gets when the market is at
// pricePaise: worse by slippageBps, rounded up to a whole paisa. A buy pays
// more, a sell gets less.
func fillPaise(pricePaise, slippageBps int64, buy bool) int64 {
	// 10000 basis points are 100%, so the slippage is price * bps / 10000. Go drops
	// the fraction when it divides; adding 9999 first rounds up instead.
	// Example: 100100 paise at 5 bps is 50.05, so (500500 + 9999) / 10000 = 51.
	slippage := (pricePaise*slippageBps + 9999) / 10000
	if buy {
		return pricePaise + slippage
	}
	return max(1, pricePaise-slippage) // never free
}

// stopHit reports whether the 1m candle row reached t's stop: a long's when
// the price fell to it, a short's when it rose to it. A stop of 0 means none.
func stopHit(t *trade, row db.Candle) bool {
	stop := t.entry.StopPaise
	if stop == 0 {
		return false
	}
	if t.entry.Side == strategy.Short {
		return row.HighPaise >= stop
	}
	return row.LowPaise <= stop
}

// stopFillPaise is the market price when t closes because the 1m candle row hits its stop:
// the stop itself, or the candle's open when the price had already jumped past it.
func stopFillPaise(t *trade, row db.Candle) int64 {
	if t.entry.Side == strategy.Short {
		return max(t.entry.StopPaise, row.OpenPaise)
	}
	return min(t.entry.StopPaise, row.OpenPaise)
}

// execute runs the saved backtest b and returns when it has finished. ctx
// ends when the browser closes the request.
//
// It replays the days one minute at a time. A signal given at the end of a
// minute fills at the open of the instrument's next 1m candle: a price the
// strategy had not seen when it decided. Every fill is worse than the market
// price by the backtest's slippage.
func (h *handler) execute(ctx context.Context, b db.Backtest) error {
	// The strategy reads its candles from this cache; the replay fills it.
	cache := candle.NewCache()

	s, err := h.buildStrategy(b.Strategy, b.Params, b.InstrumentIds, cache)
	if err != nil {
		return fmt.Errorf("%w: %w", errCannotRun, err)
	}

	// Load the candles from before the first day, so the strategy can give
	// signals from the start.
	tfs := s.GetBackdatedCandleCount()
	if err := warmUpCache(ctx, h.queries, cache, tfs, b); err != nil {
		return err
	}

	// How far the history sync got for each instrument, to refuse days with gaps.
	syncs, err := h.queries.ListCandleSyncs(ctx, db.ListCandleSyncsParams{
		InstrumentIds: b.InstrumentIds,
		Timeframe:     candle.TF1m.String(),
	})
	if err != nil {
		return err
	}

	var trades []*trade
	// All three are by instrument. Open trades and exits carry over to the next
	// day, entries do not.
	open := make(map[int64]*trade)              // trades entered and not exited yet
	entering := make(map[int64]strategy.Signal) // entries waiting for the instrument's next 1m candle
	exiting := make(map[int64]strategy.Signal)  // exits waiting the same way

	// Go through every calendar day of the backtest, the last one included.
	lastDay := calendar.DayStart(b.ToDate)
	for day := calendar.DayStart(b.FromDate); !day.After(lastDay); day = day.AddDate(0, 0, 1) {
		// Stop if the user left the page.
		if err := ctx.Err(); err != nil {
			return err
		}

		// Without the year's holiday list we cannot tell a trading day from a holiday.
		if !calendar.HasData(day) {
			return fmt.Errorf("%w: no holiday list for %d", errCannotRun, day.Year())
		}

		// Skip weekends and holidays.
		session, ok := calendar.SessionOn(day)
		if !ok {
			continue
		}

		// The day's 1m candles of all instruments together, oldest first.
		rows, err := h.queries.ListCandlesBetween(ctx, db.ListCandlesBetweenParams{
			InstrumentIds: b.InstrumentIds,
			Timeframe:     candle.TF1m.String(),
			FromTime:      session.OpenAt,
			ToTime:        session.CloseAt,
		})
		if err != nil {
			return err
		}
		// The market was open, so no candles means our data is missing.
		if len(rows) == 0 {
			return fmt.Errorf("%w: no 1m candles on %s", errCannotRun, day.Format(time.DateOnly))
		}
		if err := checkDay(day, syncs, rows); err != nil {
			return fmt.Errorf("%w: %w", errCannotRun, err)
		}

		squareOffAt := session.CloseAt.Add(-squareOffBefore)
		lastPrice := make(map[int64]int64) // newest 1m close of the day, by instrument

		// Go through the session minute by minute, as it happened live.
		next := 0 // first row not replayed yet
		for minute := session.OpenAt; minute.Before(session.CloseAt); minute = minute.Add(time.Minute) {
			// Replay this minute's candles, one per instrument that traded in it.
			// next remembers where to go on in the next minute.
			for ; next < len(rows) && !rows[next].StartAt.After(minute); next++ {
				row := rows[next]

				// Trades fill at the open, so a candle without one is bad data.
				if row.OpenPaise <= 0 {
					return fmt.Errorf("%w: the 1m candle of instrument %d at %s has no open price",
						errCannotRun, row.InstrumentID, row.StartAt.In(config.IST).Format("2006-01-02 15:04"))
				}

				// An exit was waiting for this candle: close the trade at its open.
				// Exits go before entries, so one candle can close a trade and open
				// the next. Closing a short is a buy.
				if signal, ok := exiting[row.InstrumentID]; ok {
					t := open[row.InstrumentID]
					t.exit, t.exitAt, t.exitPricePaise = signal, row.StartAt, fillPaise(row.OpenPaise, b.SlippageBps, t.entry.Side == strategy.Short)
					delete(open, row.InstrumentID)
					delete(exiting, row.InstrumentID)
				}

				// An entry was waiting for this candle: open a trade at its open, for as
				// many shares as the amount buys. Skip it if that is not even one.
				if signal, ok := entering[row.InstrumentID]; ok {
					delete(entering, row.InstrumentID)
					price := fillPaise(row.OpenPaise, b.SlippageBps, signal.Side == strategy.Long)
					if quantity := b.AmountPerTradePaise / price; quantity > 0 {
						t := &trade{entry: signal, entryAt: row.StartAt, entryPricePaise: price, quantity: quantity}
						trades = append(trades, t)
						open[row.InstrumentID] = t
					}
				}

				// The price reached an open trade's stop in this candle: close the
				// trade at the stop, or at the open if the price jumped past it.
				if t, ok := open[row.InstrumentID]; ok && stopHit(t, row) {
					t.exit = strategy.Signal{
						InstrumentID: row.InstrumentID,
						Action:       strategy.Exit,
						Side:         t.entry.Side,
						Reason:       "stop loss",
					}
					t.exitAt, t.exitPricePaise = row.StartAt, fillPaise(stopFillPaise(t, row), b.SlippageBps, t.entry.Side == strategy.Short)
					delete(open, row.InstrumentID)
				}

				lastPrice[row.InstrumentID] = row.ClosePaise

				// Add the minute to the candle of each timeframe the strategy uses.
				for tf := range tfs {
					cache.AddMinute(session, tf, toCandle(row))
				}
			}

			now := minute.Add(time.Minute) // the minute's candles are complete only at its end

			// No trade opens from here on, and an entry never waits for the next day.
			// Shorts may not stay open overnight: buy them all back at the last price.
			if now.Equal(squareOffAt) {
				clear(entering)
				for id, t := range open {
					if t.entry.Side != strategy.Short {
						continue
					}
					t.exit = strategy.Signal{InstrumentID: id, Action: strategy.Exit, Side: strategy.Short, Reason: "square-off"}
					t.exitAt, t.exitPricePaise = now, fillPaise(lastPrice[id], b.SlippageBps, true)
					delete(open, id)
					delete(exiting, id)
				}
			}

			// Ask which open trades to exit. The exits wait for the next candle.
			for _, signal := range s.Out(now, slices.Sorted(maps.Keys(open))) {
				// Ignore an exit without an open trade, or for the other side.
				t, isOpen := open[signal.InstrumentID]
				if !isOpen || signal.Side != t.entry.Side {
					continue
				}
				exiting[signal.InstrumentID] = signal
			}

			// Ask what to enter. The entries wait for the next candle too.
			for _, signal := range s.In(now) {
				// Too late in the day for a new trade: drop the signal.
				if !now.Before(squareOffAt) {
					continue
				}
				// One trade per instrument: ignore an entry while one is open, unless
				// that one is about to exit.
				_, isOpen := open[signal.InstrumentID]
				_, isExiting := exiting[signal.InstrumentID]
				if isOpen && !isExiting {
					continue
				}
				entering[signal.InstrumentID] = signal
			}
		}

		// The day is over: the strategy sees its official 1d candle from tomorrow.
		if _, ok := tfs[candle.TF1d]; ok {
			if err := setOfficialDay(ctx, h.queries, cache, b.InstrumentIds, day); err != nil {
				return err
			}
		}
	}

	// Exits still waiting have no candle left to fill at, so they are dropped.
	return h.saveTrades(ctx, b.ID, trades)
}

// checkDay returns an error naming the instruments whose 1m candles of day
// cannot be trusted: the history sync has not reached the day, so minutes
// marketd missed live are still missing, or rows, the day's candles, has none.
// A synced day may lack single minutes: nobody traded in them.
func checkDay(day time.Time, syncs []db.ListCandleSyncsRow, rows []db.Candle) error {
	traded := make(map[int64]bool)
	for _, row := range rows {
		traded[row.InstrumentID] = true
	}

	var unsynced, empty []string
	for _, s := range syncs {
		switch {
		case s.SyncedTo == nil || s.SyncedTo.Before(day):
			unsynced = append(unsynced, s.Tradingsymbol)
		case !traded[s.ID]:
			empty = append(empty, s.Tradingsymbol)
		}
	}

	date := day.Format(time.DateOnly)
	if len(unsynced) > 0 {
		return fmt.Errorf("the 1m candles of %s are not synced up to %s: run the candle-history job", strings.Join(unsynced, ", "), date)
	}
	if len(empty) > 0 {
		return fmt.Errorf("no 1m candles of %s on %s", strings.Join(empty, ", "), date)
	}
	return nil
}

// saveTrades replaces the saved trades of a backtest with trades.
func (h *handler) saveTrades(ctx context.Context, backtestID int64, trades []*trade) error {
	// Turn each trade into a table row.
	rows := make([]db.InsertBacktestTradesParams, 0, len(trades))
	for _, t := range trades {
		row := db.InsertBacktestTradesParams{
			BacktestID:      backtestID,
			InstrumentID:    t.entry.InstrumentID,
			Side:            string(t.entry.Side),
			EnteredAt:       t.entryAt,
			EntryPricePaise: t.entryPricePaise,
			EntryReason:     t.entry.Reason,
			Quantity:        t.quantity,
		}
		// Only a closed trade has an exit; for an open one the columns stay NULL.
		if !t.exitAt.IsZero() {
			row.ExitedAt = &t.exitAt
			row.ExitPricePaise = &t.exitPricePaise
			row.ExitReason = &t.exit.Reason
		}
		rows = append(rows, row)
	}

	// Delete and insert in one transaction: if either fails, the old trades stay.
	return pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		if err := q.DeleteBacktestTrades(ctx, backtestID); err != nil {
			return err
		}
		_, err := q.InsertBacktestTrades(ctx, rows)
		return err
	})
}

// warmUpCache fills cache with the newest candles from before the backtest's
// first day: for each timeframe in tfs, as many per instrument as it says.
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

		// The rows come oldest first, the order the cache needs.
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

	// Same start time as the built candle, so Set replaces it. An instrument
	// without a stored 1d candle keeps the built one.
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
