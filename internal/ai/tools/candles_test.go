package tools

import (
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
)

// 2026-11-25 is a Wednesday with a normal session.
func TestFormatCandles(t *testing.T) {
	day := func(d int) time.Time { return time.Date(2026, 11, d, 0, 0, 0, 0, config.IST).UTC() }
	got := formatCandles(
		db.ListUniverseRow{Segment: "NSE_EQ", Tradingsymbol: "RELIANCE"}, candle.TF1d,
		[]db.ListCandlesRow{
			{StartAt: day(25), OpenPaise: 154000, HighPaise: 155230, LowPaise: 153605, ClosePaise: 154875, Volume: 42},
			{StartAt: day(23), OpenPaise: 100, HighPaise: 100, LowPaise: 5, ClosePaise: 100, Volume: 7},
		},
		day(25).Add(11*time.Hour))
	want := `now: Wed 2026-11-25 11:00:00 IST
NSE_EQ:RELIANCE 1d
start,open,high,low,close,volume,status
2026-11-25 00:00,1540.00,1552.30,1536.05,1548.75,42,forming
2026-11-23 00:00,1.00,1.00,0.05,1.00,7,
`
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}

func TestFindInstrument(t *testing.T) {
	universe := []db.ListUniverseRow{
		{ID: 1, Segment: "BSE_EQ", Tradingsymbol: "RELIANCE", Listed: true},
		{ID: 2, Segment: "NSE_EQ", Tradingsymbol: "RELIANCE", Listed: true},
		{ID: 3, Segment: "NSE_EQ", Tradingsymbol: "TCS"}, // the old row of a symbol with a new token
		{ID: 4, Segment: "NSE_EQ", Tradingsymbol: "TCS", Listed: true},
		{ID: 5, Segment: "NSE_INDEX", Tradingsymbol: "NIFTY 50", Listed: true},
	}
	for symbol, want := range map[string]int64{
		"TCS":             4,
		" nifty 50 ":      5,
		"NSE_EQ:RELIANCE": 2,
		"bse_eq:reliance": 1,
	} {
		if in, msg := findInstrument(universe, symbol); in.ID != want || msg != "" {
			t.Errorf("%q = %d, %q; want %d", symbol, in.ID, msg, want)
		}
	}

	for symbol, want := range map[string]string{
		"RELIANCE": `"RELIANCE" matches more than one, use one of: BSE_EQ:RELIANCE, NSE_EQ:RELIANCE`,
		"nifty":    `"nifty" is not a listed instrument in the universe. Use one of: BSE_EQ:RELIANCE, NSE_EQ:RELIANCE, NSE_EQ:TCS, NSE_INDEX:NIFTY 50`,
	} {
		if _, msg := findInstrument(universe, symbol); msg != want {
			t.Errorf("%q: msg %q, want %q", symbol, msg, want)
		}
	}
	if _, msg := findInstrument(nil, "TCS"); msg != "The universe has no listed instruments: the admin adds them on the Universe page." {
		t.Errorf("empty universe: msg %q", msg)
	}
}
