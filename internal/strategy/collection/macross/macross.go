// Package macross is the sample strategy: it enters when a fast simple moving
// average crosses a slow one and exits on the opposite cross.
package macross

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
	"github.com/accruett/trading/internal/strategy/indicator"
)

// Params configure one macross run.
type Params struct {
	Timeframe     candle.TimeFrame
	InstrumentIDs []int64
	Fast          int // fast SMA length, in candles
	Slow          int // slow SMA length, in candles
	Source        indicator.Source
	Direction     strategy.Side
}

// Strategy is a moving average crossover over the cached candles of
// Params.InstrumentIDs.
type Strategy struct {
	params Params
	cache  *candle.Cache
}

// Validate reports whether p describes a runnable macross: Fast at least 1,
// Slow longer than Fast, and Direction Long or Short.
func (p Params) Validate() error {
	switch {
	case p.Fast < 1:
		return errors.New("fast length must be at least 1")
	case p.Slow <= p.Fast:
		return errors.New("slow length must be longer than fast")
	case p.Direction != strategy.Long && p.Direction != strategy.Short:
		return errors.New("direction must be long or short")
	}
	return nil
}

// NewStrategy returns a Strategy reading candles from cache, or an error if
// params are not valid.
func NewStrategy(params Params, cache *candle.Cache) (*Strategy, error) {
	if err := params.Validate(); err != nil {
		return nil, fmt.Errorf("macross: %w", err)
	}
	return &Strategy{params: params, cache: cache}, nil
}

// Factory builds a Strategy from params given as JSON; it is what
// cmd/engine registers.
func Factory(params json.RawMessage, cache *candle.Cache) (strategy.Strategy, error) {
	var p Params
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, fmt.Errorf("macross params: %w", err)
	}
	return NewStrategy(p, cache)
}

// In returns the instruments whose fast SMA crossed the slow SMA on the
// newest closed candle at now, in Params.Direction: above it for Long, below
// it for Short. A candle still forming at now is ignored.
func (s *Strategy) In(now time.Time) (result []int64) {
	const smaCountNeeded = 2 // previous and current SMA, to detect a cross

	for _, id := range s.params.InstrumentIDs {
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

// Out returns the exit signals; not built yet.
func (s *Strategy) Out() {
}
