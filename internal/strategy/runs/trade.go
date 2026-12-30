package runs

import (
	"errors"
	"log/slog"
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

// paperEntry returns the trade that signal opens in run at now, filled at the
// close of last, the instrument's newest 1m candle, plus slippage. An error
// says why the trade is refused.
func paperEntry(run db.StrategyRun, signal strategy.Signal, last candle.Candle, session calendar.Session, now time.Time) (db.CreateStrategyRunTradeParams, error) {
	var trade db.CreateStrategyRunTradeParams

	if !now.Before(session.CloseAt.Add(-strategy.SquareOffBefore)) {
		return trade, errors.New("too close to the market close")
	}
	if last.ClosePaise <= 0 || now.Sub(last.StartAt) >= maxPriceAge {
		return trade, errors.New("no recent price")
	}

	price := strategy.FillPaise(last.ClosePaise, *run.SlippageBps, signal.Side == strategy.Long)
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

// enter takes signal as a paper trade of r and adds it to r's trades, unless
// it is refused or the instrument already has an open trade.
func (m *Manager) enter(r *ActiveRun, signal strategy.Signal, session calendar.Session, now time.Time, log *slog.Logger) {
	var last candle.Candle
	if candles := m.cache.Last(candle.TF1m, signal.InstrumentID, 1); len(candles) > 0 {
		last = candles[0]
	}

	entry, err := paperEntry(r.Row, signal, last, session, now)
	if err != nil {
		log.Info("entry refused", "err", err)
		return
	}

	trade, err := m.queries.CreateStrategyRunTrade(m.ctx, entry)
	if errors.Is(err, pgx.ErrNoRows) {
		return // the instrument already has an open trade
	}
	if err != nil {
		log.Error("save entry failed", "err", err)
		return
	}

	r.trades = append(r.trades, trade)

	log.Info("trade opened", "trade_id", trade.ID, "side", trade.Side, "quantity", trade.Quantity,
		"price_paise", trade.EntryPricePaise, "stop_paise", trade.StopPaise, "reason", trade.EntryReason)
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
