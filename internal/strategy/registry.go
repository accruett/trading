package strategy

import (
	"encoding/json"
	"errors"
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

// BuildStrategy builds the strategy registered as name, or says what is wrong
// with its params, a missing or unknown name included.
func (r *Registry) BuildStrategy(name string, params json.RawMessage, instrumentIDs []int64, cache *candle.Cache) (Strategy, error) {
	d, ok := r.definitions[name]
	if !ok {
		return nil, fmt.Errorf("unknown strategy %q", name)
	}
	s, err := d.Factory(params, instrumentIDs, cache)
	if err != nil {
		return nil, err
	}
	if err := checkParamNames(params, d.Fields); err != nil {
		return nil, err
	}
	return s, nil
}

// checkParamNames returns an error when params does not have exactly the
// names in fields, each with a value. Go's JSON decoding ignores an unknown
// name, the case of a name, a missing one and a null, so the strategy itself
// cannot tell.
func checkParamNames(params json.RawMessage, fields []Field) error {
	var got map[string]json.RawMessage
	if err := json.Unmarshal(params, &got); err != nil {
		return errors.New("params must be a JSON object")
	}
	for _, f := range fields {
		if v, ok := got[f.Name]; !ok || string(v) == "null" {
			return fmt.Errorf("params: %s is missing", f.Name)
		}
		delete(got, f.Name)
	}
	for name := range got {
		return fmt.Errorf("params: unknown name %q", name)
	}
	return nil
}
