package strategy_test

import (
	"encoding/json"
	"slices"
	"testing"
	"time"

	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// echoStrategy is a strategy that remembers what it was built with.
type echoStrategy struct {
	params        string
	instrumentIDs []int64
}

func (s echoStrategy) In(time.Time) []strategy.Signal                    { return nil }
func (s echoStrategy) Out(time.Time) []strategy.Signal                   { return nil }
func (s echoStrategy) GetBackdatedCandleCount() map[candle.TimeFrame]int { return nil }

// echo is a Factory whose strategy holds the params and instruments it was
// given.
func echo(params json.RawMessage, instrumentIDs []int64, _ *candle.Cache) (strategy.Strategy, error) {
	return echoStrategy{params: string(params), instrumentIDs: instrumentIDs}, nil
}

func TestRegistry(t *testing.T) {
	r := strategy.NewRegistry()
	if err := r.Register("echo", strategy.Definition{Factory: echo}); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	t.Run("builds registered strategy", func(t *testing.T) {
		got, err := r.BuildStrategy("echo", json.RawMessage(`{"a":1}`), []int64{7, 8}, candle.NewCache())
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		s, ok := got.(echoStrategy)
		if !ok || s.params != `{"a":1}` || !slices.Equal(s.instrumentIDs, []int64{7, 8}) {
			t.Errorf("New() = %+v; want the params and instruments passed to the factory", got)
		}
	})

	t.Run("refuses name registered twice", func(t *testing.T) {
		if err := r.Register("echo", strategy.Definition{Factory: echo}); err == nil {
			t.Error("Register() error = nil; want an error for a duplicate name")
		}
	})

	t.Run("unknown name", func(t *testing.T) {
		if _, err := r.BuildStrategy("missing", nil, nil, candle.NewCache()); err == nil {
			t.Error("New() error = nil; want an error for an unknown name")
		}
	})
}

func TestRegistryNames(t *testing.T) {
	r := strategy.NewRegistry()
	for _, name := range []string{"b", "c", "a"} {
		if err := r.Register(name, strategy.Definition{Factory: echo}); err != nil {
			t.Fatalf("Register(%q) error = %v", name, err)
		}
	}
	if got, want := r.Names(), []string{"a", "b", "c"}; !slices.Equal(got, want) {
		t.Errorf("Names() = %v; want %v", got, want)
	}
}
