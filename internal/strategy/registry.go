package strategy

import (
	"encoding/json"
	"fmt"
	"maps"
	"slices"

	"github.com/accruett/trading/internal/market/candle"
)

// Factory builds one strategy from its params and instruments, both stored on
// a backtest or strategy run, and the candle cache it reads. The params JSON
// never holds the instruments.
type Factory func(params json.RawMessage, instrumentIDs []int64, cache *candle.Cache) (Strategy, error)

// Registry holds the strategies a user can pick, by name.
type Registry struct {
	definitions map[string]Definition
}

// NewRegistry returns an empty Registry.
func NewRegistry() *Registry {
	return &Registry{definitions: make(map[string]Definition)}
}

// Names returns the registered strategy names, sorted.
func (r *Registry) Names() []string {
	return slices.Sorted(maps.Keys(r.definitions))
}

// Fields returns the params the strategy registered as name asks for, nil for
// an unknown name.
func (r *Registry) Fields(name string) []Field {
	return r.definitions[name].Fields
}

// Register adds the strategy name, defined by d. A name registered twice is
// an error.
func (r *Registry) Register(name string, d Definition) error {
	if _, ok := r.definitions[name]; ok {
		return fmt.Errorf("strategy %q registered twice", name)
	}
	r.definitions[name] = d
	return nil
}

// BuildStrategy builds the strategy registered as name.
func (r *Registry) BuildStrategy(name string, params json.RawMessage, instrumentIDs []int64, cache *candle.Cache) (Strategy, error) {
	d, ok := r.definitions[name]
	if !ok {
		return nil, fmt.Errorf("unknown strategy %q", name)
	}
	return d.Factory(params, instrumentIDs, cache)
}
