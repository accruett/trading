package indicator_test

import (
	"testing"

	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy/indicator"
)

// closes returns candles with the given close prices, oldest first; high is
// close+10 so a test can tell which source SMA read.
func closes(paise ...int64) []candle.Candle {
	cs := make([]candle.Candle, len(paise))
	for i, p := range paise {
		cs[i] = candle.Candle{HighPaise: p + 10, ClosePaise: p}
	}
	return cs
}

func TestSMA(t *testing.T) {
	cs := closes(100, 110, 120, 130)

	tests := []struct {
		name    string
		candles []candle.Candle
		length  int
		src     indicator.Source
		want    float64
		wantOK  bool
	}{
		{"all candles", cs, 4, indicator.Close, 115, true},
		{"newest only", cs, 2, indicator.Close, 125, true},
		{"length one", cs, 1, indicator.Close, 130, true},
		{"previous bar", cs[:len(cs)-1], 2, indicator.Close, 115, true},
		{"other source", cs, 2, indicator.High, 135, true},
		{"fractional", closes(100, 101), 2, indicator.Close, 100.5, true},
		{"too few candles", cs, 5, indicator.Close, 0, false},
		{"no candles", nil, 1, indicator.Close, 0, false},
		{"zero length", cs, 0, indicator.Close, 0, false},
		{"negative length", cs, -1, indicator.Close, 0, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, ok := indicator.SMA(tt.candles, tt.length, tt.src)
			if got != tt.want || ok != tt.wantOK {
				t.Errorf("SMA() = %v, %v; want %v, %v", got, ok, tt.want, tt.wantOK)
			}
		})
	}
}
