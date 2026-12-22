package macross

import (
	"time"

	"github.com/accruett/trading/internal/strategy"
)

// In returns an entry signal for each instrument whose SMAs crossed in
// Params.Direction on the newest closed candle at now.
func (s *Strategy) In(now time.Time) (result []strategy.Signal) {
	for _, id := range s.instrumentIDs {
		if !s.crossed(id, s.params.Direction, now) {
			continue
		}

		// A cross needs candles, so there is always a newest one.
		last := s.cache.Last(s.params.Timeframe, id, 1)[0]

		result = append(result, strategy.Signal{
			InstrumentID: id,
			Action:       strategy.Enter,
			Side:         s.params.Direction,
			StopPaise:    s.stopPaise(last.ClosePaise),
			Reason:       "SMA cross",
		})
	}

	return result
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
