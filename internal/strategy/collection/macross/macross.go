// Package macross is the sample strategy: it enters when a fast simple moving
// average crosses a slow one and exits when it is on the other side again.
package macross

import (
	"encoding/json"
	"errors"
	"fmt"

	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
	"github.com/accruett/trading/internal/strategy/indicator"
)

// previous and current SMA, to detect a cross
const smaCountNeeded int = 2

// Params configure one macross run.
type Params struct {
	Timeframe   candle.TimeFrame
	Fast        int // fast SMA length, in candles
	Slow        int // slow SMA length, in candles
	Source      indicator.Source
	Direction   strategy.Side
	StopPercent int // protective stop, in percent away from the price at the signal
}

// Strategy is a moving average crossover over the cached candles of its
// instruments.
type Strategy struct {
	params        Params
	instrumentIDs []int64
	cache         *candle.Cache
}

// Validate reports whether p describes a runnable macross: Fast at least 1,
// Slow longer than Fast, Direction Long or Short, a known Source, and
// StopPercent from 1 to 50.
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
	case p.StopPercent < 1 || p.StopPercent > 50:
		return errors.New("stop must be between 1 and 50 percent")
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

// GetBackdatedCandleCount returns the candles In reads, for its one timeframe.
func (s *Strategy) GetBackdatedCandleCount() map[candle.TimeFrame]int {
	countMap := make(map[candle.TimeFrame]int)
	countMap[s.params.Timeframe] = max(s.params.Fast, s.params.Slow) + smaCountNeeded

	return countMap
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
		{Name: "StopPercent", Label: "Stop loss %", Type: strategy.Number, Default: 2},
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
