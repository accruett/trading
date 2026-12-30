package macross

import (
	"slices"
	"time"

	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// In returns an entry signal for each instrument whose SMAs crossed in
// Params.Direction on the newest closed candle at now, unless one of trades
// already came from that cross.
func (s *Strategy) In(now time.Time, trades []strategy.Trade) (result []strategy.Signal) {
	for _, id := range s.instrumentIDs {
		last, ok := s.crossed(id, s.params.Direction, now)
		if !ok || s.entered(trades, last) {
			continue
		}

		// The entry fills near the newest price. The candle of the cross can be
		// much older, if the instrument has not traded since.
		price := last.ClosePaise
		if newest := s.cache.Last(s.params.Timeframe, id, 1); len(newest) > 0 {
			price = newest[0].ClosePaise
		}

		result = append(result, strategy.Signal{
			InstrumentID: id,
			Action:       strategy.Enter,
			Side:         s.params.Direction,
			StopPaise:    s.stopPaise(price),
			Reason:       "SMA cross",
		})
	}

	return result
}

// entered reports whether one of trades came from the cross on c, the newest
// closed candle: its signal was given after c closed.
func (s *Strategy) entered(trades []strategy.Trade, c candle.Candle) bool {
	return slices.ContainsFunc(trades, func(t strategy.Trade) bool {
		return t.InstrumentID == c.InstrumentID && !candle.Forming(c.StartAt, s.params.Timeframe, t.SignalAt)
	})
}

// stopPaise is the protective stop of an entry at pricePaise: StopPercent
// below it for a long, above it for a short.
func (s *Strategy) stopPaise(pricePaise int64) int64 {
	distance := pricePaise * int64(s.params.StopPercent) / 100
	if s.params.Direction == strategy.Short {
		return pricePaise + distance
	}
	return pricePaise - distance
}
