package macross

import (
	"time"

	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
	"github.com/accruett/trading/internal/strategy/indicator"
)

// crossed reports whether the instrument's fast SMA crossed the slow SMA on
// the newest closed candle at now, and returns that candle: above it for Long,
// below it for Short. It is false unless a candle closes at now's minute, so
// every call in that minute reports the same cross. A candle still forming at
// now is ignored.
func (s *Strategy) crossed(id int64, side strategy.Side, now time.Time) (candle.Candle, bool) {
	if !candle.ClosesAt(s.params.Timeframe, now) {
		return candle.Candle{}, false
	}
	// One read, so both SMAs end on the same candle; one extra candle in
	// case the newest is forming and gets dropped.
	candles := s.cache.Last(s.params.Timeframe, id, max(s.params.Fast, s.params.Slow)+smaCountNeeded)
	if n := len(candles); n > 0 && candle.Forming(candles[n-1].StartAt, s.params.Timeframe, now) {
		candles = candles[:n-1]
	}

	fastSMA := indicator.SMA(indicator.SMAParams{Candles: candles, Length: s.params.Fast, Src: s.params.Source})
	slowSMA := indicator.SMA(indicator.SMAParams{Candles: candles, Length: s.params.Slow, Src: s.params.Source})
	if len(fastSMA) < smaCountNeeded || len(slowSMA) < smaCountNeeded {
		return candle.Candle{}, false
	}

	fastPrev, fastNow := fastSMA[len(fastSMA)-2], fastSMA[len(fastSMA)-1]
	slowPrev, slowNow := slowSMA[len(slowSMA)-2], slowSMA[len(slowSMA)-1]

	last := candles[len(candles)-1]
	if side == strategy.Long {
		return last, fastPrev <= slowPrev && fastNow > slowNow
	}
	return last, fastPrev >= slowPrev && fastNow < slowNow
}
