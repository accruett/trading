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
				LTPPaise: 187455, Volume: 1200,
				At: time.Date(2026, 11, 4, 3, 45, 3, 0, time.UTC),
			},
		},
		{
			name: "float noise rounds, not truncates",
			in:   kitemodels.Tick{InstrumentToken: 1, LastPrice: 0.29}, // 0.29*100 = 28.999…
			want: ticker.Tick{LTPPaise: 29, At: time.Time{}.UTC()},
		},
		{
			name: "derivative with OI",
			in:   kitemodels.Tick{InstrumentToken: 2, LastPrice: 102.05, OI: 75000},
			want: ticker.Tick{LTPPaise: 10205, OI: 75000, At: time.Time{}.UTC()},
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

func TestCapTokens(t *testing.T) {
	tokens := make([]uint32, tickerMaxTokens+2)
	for i := range tokens {
		tokens[i] = uint32(i + 1) //nolint:gosec // small test values
	}

	kept, skipped := capTokens(tokens[:tickerMaxTokens])
	if len(kept) != tickerMaxTokens || skipped != 0 {
		t.Errorf("at the limit: kept %d, skipped %d; want %d, 0", len(kept), skipped, tickerMaxTokens)
	}

	kept, skipped = capTokens(tokens)
	if len(kept) != tickerMaxTokens || skipped != 2 {
		t.Fatalf("over the limit: kept %d, skipped %d; want %d, 2", len(kept), skipped, tickerMaxTokens)
	}
	if kept[0] != 1 || kept[len(kept)-1] != tickerMaxTokens {
		t.Errorf("kept %d..%d, want the first ones in order: 1..%d", kept[0], kept[len(kept)-1], tickerMaxTokens)
	}
}
