package zerodha

import (
	"testing"
	"time"

	kitemodels "github.com/zerodha/gokiteconnect/v4/models"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/market/ticker"
)

func TestToTick(t *testing.T) {
	at := time.Date(2026, 11, 4, 9, 15, 3, 0, config.IST)
	tests := []struct {
		name string
		in   kitemodels.Tick
		want ticker.Tick
	}{
		{
			name: "equity, price rounded to paise, time in UTC",
			in: kitemodels.Tick{
				InstrumentToken: 408065, LastPrice: 1874.55, VolumeTraded: 1200,
				Timestamp: kitemodels.Time{Time: at},
			},
			want: ticker.Tick{
				Token: 408065, LTPPaise: 187455, Volume: 1200,
				At: time.Date(2026, 11, 4, 3, 45, 3, 0, time.UTC),
			},
		},
		{
			name: "float noise rounds, not truncates",
			in:   kitemodels.Tick{InstrumentToken: 1, LastPrice: 0.29}, // 0.29*100 = 28.999…
			want: ticker.Tick{Token: 1, LTPPaise: 29, At: time.Time{}.UTC()},
		},
		{
			name: "derivative with OI",
			in:   kitemodels.Tick{InstrumentToken: 2, LastPrice: 102.05, OI: 75000},
			want: ticker.Tick{Token: 2, LTPPaise: 10205, OI: 75000, At: time.Time{}.UTC()},
		},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := toTick(tt.in)
			if got != tt.want {
				t.Errorf("toTick = %+v, want %+v", got, tt.want)
			}
			if got.At.Location() != time.UTC {
				t.Errorf("At location = %s, want UTC", got.At.Location())
			}
		})
	}
}
