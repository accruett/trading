package quote_test

import (
	"testing"

	"github.com/accruett/trading/internal/market/quote"
	"github.com/accruett/trading/internal/market/ticker"
)

func TestCacheKeepsLatestPerInstrumentSortedByID(t *testing.T) {
	c := quote.NewCache()
	c.Set(ticker.Tick{InstrumentID: 2, LTPPaise: 500})
	c.Set(ticker.Tick{InstrumentID: 1, LTPPaise: 100})
	c.Set(ticker.Tick{InstrumentID: 2, LTPPaise: 510}) // replaces id 2's quote

	got := c.All()
	want := []ticker.Tick{{InstrumentID: 1, LTPPaise: 100}, {InstrumentID: 2, LTPPaise: 510}}
	if len(got) != len(want) {
		t.Fatalf("All = %+v, want %+v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Errorf("All[%d] = %+v, want %+v", i, got[i], want[i])
		}
	}
}
