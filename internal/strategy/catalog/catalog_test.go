package catalog

import (
	"encoding/json"
	"testing"

	"github.com/accruett/trading/internal/market/candle"
)

// TestDefaultsBuild: every strategy builds from the defaults its form starts
// with, so its fields and its factory agree.
func TestDefaultsBuild(t *testing.T) {
	r, err := NewRegistry()
	if err != nil {
		t.Fatalf("NewRegistry() error = %v", err)
	}
	if len(r.Names()) == 0 {
		t.Fatal("no strategy registered")
	}
	for _, name := range r.Names() {
		t.Run(name, func(t *testing.T) {
			defaults := make(map[string]any)
			for _, f := range r.Fields(name) {
				defaults[f.Name] = f.Default
			}
			params, err := json.Marshal(defaults)
			if err != nil {
				t.Fatalf("Marshal: %v", err)
			}
			if _, err := r.BuildStrategy(name, params, []int64{1}, candle.NewCache()); err != nil {
				t.Errorf("BuildStrategy(%s) error = %v", params, err)
			}
		})
	}
}
