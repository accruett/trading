package quote

import (
	"testing"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/ticker"
)

func TestToResponses(t *testing.T) {
	at := time.Date(2026, 11, 5, 3, 45, 0, 0, time.UTC)
	ticks := []ticker.Tick{
		{InstrumentID: 1, LTPPaise: 2410005, At: at},
		{InstrumentID: 2, LTPPaise: 187450, Volume: 50600, At: at},
	}
	rows := []db.InstrumentSymbolsRow{{ID: 1, Segment: "NSE_INDEX", Tradingsymbol: "NIFTY 50"}}

	got := toResponses(ticks, rows)
	if len(got) != 2 {
		t.Fatalf("len = %d, want 2", len(got))
	}
	if got[0].Tradingsymbol != "NIFTY 50" || got[0].Segment != "NSE_INDEX" || got[0].LTPPaise != 2410005 {
		t.Errorf("got[0] = %+v", got[0])
	}
	if got[1].Tradingsymbol != "" || got[1].Volume != 50600 { // no instruments row: symbol stays empty
		t.Errorf("got[1] = %+v", got[1])
	}
}
