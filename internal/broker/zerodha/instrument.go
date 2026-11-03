package zerodha

import (
	"context"
	"fmt"
	"math"
	"time"

	kiteconnect "github.com/zerodha/gokiteconnect/v4"

	"github.com/accruett/trading/internal/market/instrument"
)

// instrumentExchanges are the exchanges we sync: NSE/BSE cash and their F&O.
// CDS is left out: its ₹0.0025 tick doesn't fit in paise.
var instrumentExchanges = map[string]bool{"NSE": true, "BSE": true, "NFO": true, "BFO": true}

var _ instrument.Fetcher = Instruments

// Instruments is an instrument.Fetcher for Kite's instruments file. The file
// is public, so it needs no API key or access token. gokiteconnect takes no
// context, so ctx is unused.
func Instruments(_ context.Context) ([]instrument.Instrument, error) {
	return fetchInstruments("")
}

// fetchInstruments downloads the file from baseURI ("" is the Kite default;
// tests point it at a fake server) and keeps instrumentExchanges only.
func fetchInstruments(baseURI string) ([]instrument.Instrument, error) {
	kc := kiteconnect.New("")  // no API key, so no Authorization header is sent
	kc.SetTimeout(time.Minute) // the default 7s is for small JSON calls; this is a ~9 MB file
	if baseURI != "" {
		kc.SetBaseURI(baseURI)
	}
	all, err := kc.GetInstruments()
	if err != nil {
		return nil, fmt.Errorf("kite instruments: %w", err)
	}
	out := make([]instrument.Instrument, 0, len(all))
	for _, in := range all {
		if instrumentExchanges[in.Exchange] {
			out = append(out, toInstrument(in))
		}
	}
	return out, nil
}

// toInstrument maps one Kite row to our type: rupees become paise here, at
// the broker boundary, and nowhere else.
func toInstrument(in kiteconnect.Instrument) instrument.Instrument {
	return instrument.Instrument{
		Token:         int64(in.InstrumentToken),
		ExchangeToken: int64(in.ExchangeToken),
		Exchange:      in.Exchange,
		Symbol:        in.Tradingsymbol,
		Name:          in.Name,
		Segment:       in.Segment,
		Type:          in.InstrumentType,
		Expiry:        dateUTC(in.Expiry.Time),
		StrikePaise:   toPaise(in.StrikePrice),
		TickSizePaise: toPaise(in.TickSize),
		LotSize:       int64(in.LotSize),
	}
}

// toPaise converts Kite's float rupees to integer paise (₹0.05 → 5).
// Rounding matters: 0.29*100 is 28.999999999999996 in float64.
func toPaise(rupees float64) int64 {
	return int64(math.Round(rupees * 100))
}

// dateUTC keeps t's calendar date as midnight UTC. gokiteconnect parses
// "2026-11-26" as midnight IST, which is still the 25th in UTC.
func dateUTC(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}
