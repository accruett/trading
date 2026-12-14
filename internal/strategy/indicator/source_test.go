package indicator_test

import (
	"testing"

	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy/indicator"
)

func TestSourceValue(t *testing.T) {
	c := candle.Candle{OpenPaise: 100, HighPaise: 130, LowPaise: 80, ClosePaise: 120}

	tests := []struct {
		name string
		src  indicator.Source
		want float64
	}{
		{"open", indicator.Open, 100},
		{"high", indicator.High, 130},
		{"low", indicator.Low, 80},
		{"close", indicator.Close, 120},
		{"hl2", indicator.HL2, 105},       // (130+80)/2
		{"hlc3", indicator.HLC3, 110},     // (130+80+120)/3
		{"ohlc4", indicator.OHLC4, 107.5}, // (100+130+80+120)/4, keeps the half paisa
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := tt.src.Value(c); got != tt.want {
				t.Errorf("Value() = %v, want %v", got, tt.want)
			}
		})
	}
}
