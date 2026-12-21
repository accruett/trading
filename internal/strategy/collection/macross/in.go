package macross

import (
	"time"

	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
	"github.com/accruett/trading/internal/strategy/indicator"
)

// In returns the instruments whose fast SMA crossed the slow SMA on the
// newest closed candle at now, in Params.Direction: above it for Long, below
// it for Short. A candle still forming at now is ignored.
func (s *Strategy) In(now time.Time) (result []int64) {
	const smaCountNeeded = 2 // previous and current SMA, to detect a cross

	for _, id := range s.instrumentIDs {
		// One read, so both SMAs end on the same candle; one extra candle in
		// case the newest is forming and gets dropped.
		candles := s.cache.Last(s.params.Timeframe, id, max(s.params.Fast, s.params.Slow)+smaCountNeeded)
		if n := len(candles); n > 0 && candle.Forming(candles[n-1].StartAt, s.params.Timeframe, now) {
			candles = candles[:n-1]
		}

		fastSMA := indicator.SMA(indicator.SMAParams{Candles: candles, Length: s.params.Fast, Src: s.params.Source})
		slowSMA := indicator.SMA(indicator.SMAParams{Candles: candles, Length: s.params.Slow, Src: s.params.Source})
		if len(fastSMA) < smaCountNeeded || len(slowSMA) < smaCountNeeded {
			continue
		}

		fastPrev, fastNow := fastSMA[len(fastSMA)-2], fastSMA[len(fastSMA)-1]
		slowPrev, slowNow := slowSMA[len(slowSMA)-2], slowSMA[len(slowSMA)-1]

		switch s.params.Direction {
		case strategy.Long:
			if fastPrev <= slowPrev && fastNow > slowNow {
				result = append(result, id)
			}
		case strategy.Short:
			if fastPrev >= slowPrev && fastNow < slowNow {
				result = append(result, id)
			}
		}
	}

	return result
}
