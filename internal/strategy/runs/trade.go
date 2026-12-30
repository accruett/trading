package runs

import (
	"context"
	"errors"
	"log/slog"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// maxPriceAge is how long after its start a 1m candle still gives a price to
// trade at: its own minute and the next one, in which no trade may have come yet.
const maxPriceAge = 2 * time.Minute

// paperPrice is what a paper order of run fills at now: the close of last, the
// instrument's newest 1m candle, plus slippage. It fails when last is too old.
func paperPrice(run db.StrategyRun, last candle.Candle, buy bool, now time.Time) (int64, error) {
	if last.ClosePaise <= 0 || now.Sub(last.StartAt) >= maxPriceAge {
		return 0, errors.New("no recent price")
	}
	return strategy.FillPaise(last.ClosePaise, *run.SlippageBps, buy), nil
}

// stopHit reports whether pricePaise has reached t's stop: at or below it for a
// long, at or above it for a short. A stop of 0 means none.
func stopHit(t db.StrategyRunTrade, pricePaise int64) bool {
	if t.StopPaise == 0 {
		return false
	}
	if t.Side == string(strategy.Short) {
		return pricePaise >= t.StopPaise
	}
	return pricePaise <= t.StopPaise
}

// paperEntry returns the trade that signal opens in run at now, filled at
// paperPrice. An error says why the trade is refused.
func paperEntry(run db.StrategyRun, signal strategy.Signal, last candle.Candle, session calendar.Session, now time.Time) (db.CreateStrategyRunTradeParams, error) {
	var trade db.CreateStrategyRunTradeParams

	if !now.Before(session.CloseAt.Add(-strategy.SquareOffBefore)) {
		return trade, errors.New("too close to the market close")
	}
	price, err := paperPrice(run, last, signal.Side == strategy.Long, now)
	if err != nil {
		return trade, err
	}
	quantity := run.AmountPerTradePaise / price
	if quantity == 0 {
		return trade, errors.New("amount per trade does not buy one share")
	}

	trade = db.CreateStrategyRunTradeParams{
		StrategyRunID:   run.ID,
		InstrumentID:    signal.InstrumentID,
		Side:            string(signal.Side),
		Quantity:        quantity,
		SignalAt:        now,
		EnteredAt:       now, // a paper order fills at once
		EntryPricePaise: price,
		EntryReason:     signal.Reason,
		StopPaise:       signal.StopPaise,
	}
	return trade, nil
}

// checkLimits returns an error if entry would take run past its trades per day
// or its total amount. trades are the run's open ones and those closed today.
func checkLimits(run db.StrategyRun, trades []db.StrategyRunTrade, entry db.CreateStrategyRunTradeParams) error {
	today := calendar.DayStart(entry.EnteredAt)
	openedToday := int64(0)
	totalPaise := entry.EntryPricePaise * entry.Quantity // in open trades, entry included
	for _, t := range trades {
		if !t.EnteredAt.Before(today) {
			openedToday++
		}
		if t.ExitedAt == nil {
			totalPaise += t.EntryPricePaise * t.Quantity
		}
	}

	if openedToday >= run.MaxTradesPerDay {
		return errors.New("max trades per day reached")
	}
	if totalPaise > run.MaxTotalAmountPaise {
		return errors.New("max total amount reached")
	}
	return nil
}

// enter takes signal as a paper trade of r and adds it to r's trades, unless
// it is refused, the run is stopped or the instrument already has an open trade.
func (m *Manager) enter(r *ActiveRun, signal strategy.Signal, session calendar.Session, now time.Time, log *slog.Logger) {
	if r.stale {
		return // a write failed earlier in this call
	}

	entry, err := paperEntry(r.Row, signal, m.lastCandle(signal.InstrumentID), session, now)
	if err != nil {
		log.Info("entry refused", "err", err)
		return
	}
	if err := checkLimits(r.Row, r.trades, entry); err != nil {
		// Debug: a full run may refuse the same signal every second, for hours.
		log.Debug("entry refused", "err", err)
		return
	}

	ctx, cancel := context.WithTimeout(m.ctx, dbTimeout)
	defer cancel()

	trade, err := m.queries.CreateStrategyRunTrade(ctx, entry)
	if errors.Is(err, pgx.ErrNoRows) {
		// The run is stopped, or the instrument already has an open trade. If r
		// does not know that trade, its limits are wrong too: load the trades again.
		r.stale = !slices.ContainsFunc(r.trades, func(t db.StrategyRunTrade) bool {
			return t.ExitedAt == nil && t.InstrumentID == signal.InstrumentID
		})
		return
	}
	if err != nil {
		r.stale = true
		log.Error("save entry failed", "err", err)
		return
	}

	r.trades = append(r.trades, trade)

	log.Info("trade opened", "trade_id", trade.ID, "side", trade.Side, "quantity", trade.Quantity,
		"price_paise", trade.EntryPricePaise, "stop_paise", trade.StopPaise, "reason", trade.EntryReason)
}

// exit closes the open trade of r that signal names. If it cannot, the trade
// stays open, and closes when the strategy gives the signal again.
func (m *Manager) exit(r *ActiveRun, signal strategy.Signal, now time.Time, log *slog.Logger) {
	i := slices.IndexFunc(r.trades, func(t db.StrategyRunTrade) bool {
		return t.ExitedAt == nil && t.InstrumentID == signal.InstrumentID && t.Side == string(signal.Side)
	})
	if i < 0 {
		return // no open trade on that side
	}

	// Closing a short is a buy.
	price, err := paperPrice(r.Row, m.lastCandle(signal.InstrumentID), signal.Side == strategy.Short, now)
	if err != nil {
		log.Info("exit refused", "err", err)
		return
	}

	m.closeTrade(r, r.trades[i], price, signal.Reason, now, log)
}

// checkStops closes the open trades of r whose price has reached their stop.
// They fill at that price, which may be past the stop.
func (m *Manager) checkStops(r *ActiveRun, now time.Time, log *slog.Logger) {
	for _, t := range r.trades {
		if t.ExitedAt != nil {
			continue
		}

		last := m.lastCandle(t.InstrumentID)
		// Closing a short is a buy.
		price, err := paperPrice(r.Row, last, t.Side == string(strategy.Short), now)
		if err != nil || !stopHit(t, last.ClosePaise) {
			continue
		}

		m.closeTrade(r, t, price, "stop loss", now, log.With("instrument_id", t.InstrumentID))
	}
}

// squareOff buys back the open shorts of r from strategy.SquareOffBefore before
// the close on, and at any time those left open on an earlier day.
func (m *Manager) squareOff(r *ActiveRun, session calendar.Session, now time.Time, log *slog.Logger) {
	squareOffAt := session.CloseAt.Add(-strategy.SquareOffBefore)
	today := calendar.DayStart(now)

	for _, t := range r.trades {
		if t.ExitedAt != nil || t.Side != string(strategy.Short) {
			continue
		}
		if now.Before(squareOffAt) && !t.EnteredAt.Before(today) {
			continue
		}

		price, err := paperPrice(r.Row, m.lastCandle(t.InstrumentID), true, now)
		if err != nil {
			continue // no recent price: tried again on the next call
		}

		m.closeTrade(r, t, price, "square-off", now, log.With("instrument_id", t.InstrumentID))
	}
}

// closeTrade saves that t, an open trade of r, closed at pricePaise, and
// updates it in r's trades.
func (m *Manager) closeTrade(r *ActiveRun, t db.StrategyRunTrade, pricePaise int64, reason string, now time.Time, log *slog.Logger) {
	if r.stale {
		return // a write failed earlier in this call
	}

	ctx, cancel := context.WithTimeout(m.ctx, dbTimeout)
	defer cancel()

	closed, err := m.queries.CloseStrategyRunTrade(ctx, db.CloseStrategyRunTradeParams{
		ID:             t.ID,
		ExitedAt:       now, // a paper order fills at once
		ExitPricePaise: pricePaise,
		ExitReason:     reason,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		// The run is stopped, or an earlier exit was saved but its answer got lost.
		if err := m.loadTrades(r, now); err != nil {
			r.stale = true
			log.Error("load trades failed", "err", err)
		}
		return
	}
	if err != nil {
		r.stale = true
		log.Error("save exit failed", "err", err)
		return
	}

	for i := range r.trades {
		if r.trades[i].ID == closed.ID {
			r.trades[i] = closed
		}
	}

	log.Info("trade closed", "trade_id", closed.ID, "side", closed.Side, "quantity", closed.Quantity,
		"price_paise", pricePaise, "reason", reason)
}

// loadTrades replaces r's trades with the saved ones: the open ones and those
// closed on now's day.
func (m *Manager) loadTrades(r *ActiveRun, now time.Time) error {
	ctx, cancel := context.WithTimeout(m.ctx, dbTimeout)
	defer cancel()

	trades, err := m.queries.ListCurrentStrategyRunTrades(ctx, db.ListCurrentStrategyRunTradesParams{
		StrategyRunID: r.Row.ID,
		ClosedSince:   calendar.DayStart(now),
	})
	if err != nil {
		return err
	}
	r.trades = trades
	r.stale = false
	return nil
}

// lastCandle returns the instrument's newest 1m candle, a zero one if the
// cache has none.
func (m *Manager) lastCandle(instrumentID int64) candle.Candle {
	if candles := m.cache.Last(candle.TF1m, instrumentID, 1); len(candles) > 0 {
		return candles[0]
	}
	return candle.Candle{}
}

// strategyTrades returns rows as a strategy sees them.
func strategyTrades(rows []db.StrategyRunTrade) []strategy.Trade {
	trades := make([]strategy.Trade, 0, len(rows))
	for _, row := range rows {
		t := strategy.Trade{
			InstrumentID:    row.InstrumentID,
			Side:            strategy.Side(row.Side),
			SignalAt:        row.SignalAt,
			EntryPricePaise: row.EntryPricePaise,
		}
		// The exit columns are NULL while the trade is open.
		if row.ExitedAt != nil {
			t.ExitedAt = *row.ExitedAt
		}
		if row.ExitPricePaise != nil {
			t.ExitPricePaise = *row.ExitPricePaise
		}
		trades = append(trades, t)
	}
	return trades
}
