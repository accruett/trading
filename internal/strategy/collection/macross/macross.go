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
	Timeframe candle.TimeFrame
	Fast      int // fast SMA length, in candles
	Slow      int // slow SMA length, in candles
	Source    indicator.Source
	Direction strategy.Side
}

// Strategy is a moving average crossover over the cached candles of its
// instruments.
type Strategy struct {
	params        Params
	instrumentIDs []int64
	cache         *candle.Cache
}

// Validate reports whether p describes a runnable macross: Fast at least 1,
// Slow longer than Fast, Direction Long or Short, and a known Source.
func (p Params) Validate() error {
	switch {
	case p.Fast < 1:
		return errors.New("fast length must be at least 1")
	case p.Slow <= p.Fast:
		return errors.New("slow length must be longer than fast")
	case p.Direction != strategy.Long && p.Direction != strategy.Short:
		return errors.New("direction must be long or short")
	case p.Source < indicator.Open || p.Source > indicator.OHLC4:
		return errors.New("source is not a known price")
	}
	return nil
}

// NewStrategy returns a Strategy for instrumentIDs reading candles from
// cache, or an error if params are not valid.
func NewStrategy(params Params, instrumentIDs []int64, cache *candle.Cache) (*Strategy, error) {
	if err := params.Validate(); err != nil {
		return nil, fmt.Errorf("macross: %w", err)
	}
	return &Strategy{params: params, instrumentIDs: instrumentIDs, cache: cache}, nil
}

// Definition is what a strategy.Registry registers: Factory, and one field
// per Params field, named after it.
var Definition = strategy.Definition{
	Factory: Factory,
	Fields: []strategy.Field{
		{Name: "Timeframe", Label: "Timeframe", Type: strategy.Select, Default: candle.TF5m, Options: []strategy.Option{
			{Value: candle.TF1m, Label: "1m"},
			{Value: candle.TF5m, Label: "5m"},
			{Value: candle.TF15m, Label: "15m"},
			{Value: candle.TF1h, Label: "1h"},
			{Value: candle.TF1d, Label: "1d"},
		}},
		{Name: "Fast", Label: "Fast SMA", Type: strategy.Number, Default: 9},
		{Name: "Slow", Label: "Slow SMA", Type: strategy.Number, Default: 21},
		{Name: "Source", Label: "Source", Type: strategy.Select, Default: indicator.Close, Options: []strategy.Option{
			{Value: indicator.Open, Label: "Open"},
			{Value: indicator.High, Label: "High"},
			{Value: indicator.Low, Label: "Low"},
			{Value: indicator.Close, Label: "Close"},
			{Value: indicator.HL2, Label: "HL2"},
			{Value: indicator.HLC3, Label: "HLC3"},
			{Value: indicator.OHLC4, Label: "OHLC4"},
		}},
		{Name: "Direction", Label: "Direction", Type: strategy.Select, Default: strategy.Long, Options: []strategy.Option{
			{Value: strategy.Long, Label: "Long"},
			{Value: strategy.Short, Label: "Short"},
		}},
	},
}

// Factory builds a Strategy for instrumentIDs from params given as JSON.
func Factory(params json.RawMessage, instrumentIDs []int64, cache *candle.Cache) (strategy.Strategy, error) {
	var p Params
	if err := json.Unmarshal(params, &p); err != nil {
		return nil, fmt.Errorf("macross params: %w", err)
	}
	return NewStrategy(p, instrumentIDs, cache)
}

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

// Out returns the exit signals; not built yet.
func (s *Strategy) Out() {
}
