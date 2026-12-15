package strategy_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// echoStrategy is a strategy that remembers the params it was built with.
type echoStrategy struct{ params string }

func (echoStrategy) In(time.Time) []int64 { return nil }

// echo is a Factory whose strategy holds the params it was given.
func echo(params json.RawMessage, _ *candle.Cache) (strategy.Strategy, error) {
	return echoStrategy{params: string(params)}, nil
}

func TestRegistry(t *testing.T) {
	r := strategy.NewRegistry()
	if err := r.Register("echo", echo); err != nil {
		t.Fatalf("Register() error = %v", err)
	}

	t.Run("builds registered strategy", func(t *testing.T) {
		got, err := r.New("echo", json.RawMessage(`{"a":1}`), candle.NewCache())
		if err != nil {
			t.Fatalf("New() error = %v", err)
		}
		if got != (echoStrategy{params: `{"a":1}`}) {
			t.Errorf("New() = %v; want the params passed to the factory", got)
		}
	})

	t.Run("refuses name registered twice", func(t *testing.T) {
		if err := r.Register("echo", echo); err == nil {
			t.Error("Register() error = nil; want an error for a duplicate name")
		}
	})

	t.Run("unknown name", func(t *testing.T) {
		if _, err := r.New("missing", nil, candle.NewCache()); err == nil {
			t.Error("New() error = nil; want an error for an unknown name")
		}
	})
}
