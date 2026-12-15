package strategy

import (
	"encoding/json"
	"fmt"

	"github.com/accruett/trading/internal/market/candle"
)

// Factory builds one strategy from its params, stored as JSON on a backtest
// or strategy run, and the candle cache it reads.
type Factory func(params json.RawMessage, cache *candle.Cache) (Strategy, error)

type Registry struct {
	factories map[string]Factory
}

func NewRegistry() *Registry {
	return &Registry{factories: make(map[string]Factory)}
}

// Register adds the strategy name, built by f. A name registered twice is an
// error.
func (r *Registry) Register(name string, f Factory) error {
	if _, ok := r.factories[name]; ok {
		return fmt.Errorf("strategy %q registered twice", name)
	}
	r.factories[name] = f
	return nil
}

// New builds the strategy registered as name.
func (r *Registry) New(name string, params json.RawMessage, cache *candle.Cache) (Strategy, error) {
	f, ok := r.factories[name]
	if !ok {
		return nil, fmt.Errorf("unknown strategy %q", name)
	}
	return f(params, cache)
}
