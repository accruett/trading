package indicator_test

import (
	"slices"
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
		want    []float64
	}{
		{"one full window", cs, 4, indicator.Close, []float64{115}},
		{"rolling window", cs, 2, indicator.Close, []float64{105, 115, 125}},
		{"length one", cs, 1, indicator.Close, []float64{100, 110, 120, 130}},
		{"k values from length+k-1 candles", cs, 3, indicator.Close, []float64{110, 120}},
		{"other source", cs, 2, indicator.High, []float64{115, 125, 135}},
		{"fractional", closes(100, 101), 2, indicator.Close, []float64{100.5}},
		{"too few candles", cs, 5, indicator.Close, nil},
		{"no candles", nil, 1, indicator.Close, nil},
		{"zero length", cs, 0, indicator.Close, nil},
		{"negative length", cs, -1, indicator.Close, nil},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := indicator.SMA(indicator.SMAParams{
				Candles: tt.candles,
				Length:  tt.length,
				Src:     tt.src,
			})
			if !slices.Equal(got, tt.want) || (got == nil) != (tt.want == nil) {
				t.Errorf("SMA() = %v; want %v", got, tt.want)
			}
		})
	}
}
