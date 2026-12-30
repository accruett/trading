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
// every call in that minute reports the same cross.
func (s *Strategy) crossed(id int64, side strategy.Side, now time.Time) (candle.Candle, bool) {
	if !candle.ClosesAt(s.params.Timeframe, now) {
		return candle.Candle{}, false
	}
	last, fast, slow, ok := s.smas(id, now)
	if !ok {
		return candle.Candle{}, false
	}

	if side == strategy.Long {
		return last, fast[0] <= slow[0] && fast[1] > slow[1]
	}
	return last, fast[0] >= slow[0] && fast[1] < slow[1]
}

// smas returns the newest closed candle of the instrument at now, and the fast
// and slow SMA on the candle before it and on it, in that order. A candle still
// forming at now is ignored. ok is false when there are too few candles.
func (s *Strategy) smas(id int64, now time.Time) (last candle.Candle, fast, slow []float64, ok bool) {
	// One read, so both SMAs end on the same candle; one extra candle in
	// case the newest is forming and gets dropped.
	candles := s.cache.Last(s.params.Timeframe, id, max(s.params.Fast, s.params.Slow)+smaCountNeeded)
	if n := len(candles); n > 0 && candle.Forming(candles[n-1].StartAt, s.params.Timeframe, now) {
		candles = candles[:n-1]
	}

	fast = indicator.SMA(indicator.SMAParams{Candles: candles, Length: s.params.Fast, Src: s.params.Source})
	slow = indicator.SMA(indicator.SMAParams{Candles: candles, Length: s.params.Slow, Src: s.params.Source})
	if len(fast) < smaCountNeeded || len(slow) < smaCountNeeded {
		return candle.Candle{}, nil, nil, false
	}

	return candles[len(candles)-1], fast[len(fast)-smaCountNeeded:], slow[len(slow)-smaCountNeeded:], true
}
