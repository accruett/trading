package zerodha

import (
	"context"
	"fmt"
	"math"
	"strconv"
	"strings"
	"time"

	kiteconnect "github.com/zerodha/gokiteconnect/v4"

	"github.com/accruett/trading/internal/market/instrument"
)

var _ instrument.Fetcher = InstrumentFetcher

// InstrumentFetcher is an instrument.Fetcher for Kite's instruments file. The file
// is public, so it needs no API key or access token. gokiteconnect takes no
// context, so ctx is unused.
func InstrumentFetcher(_ context.Context) ([]instrument.Instrument, error) {
	return fetchInstruments("")
}

// fetchInstruments downloads the file from baseURI ("" is the Kite default;
// tests point it at a fake server) and keeps only the rows segment maps.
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
		seg, ok := segment(in)
		if !ok {
			continue
		}
		typ, ok := instrumentType(in, seg)
		if !ok {
			continue
		}

		out = append(out, toInstrument(in, seg, typ))
	}
	return out, nil
}

// toInstrument maps one Kite row in platform segment seg to our type: rupees
// become paise here, at the broker boundary, and nowhere else.
func toInstrument(in kiteconnect.Instrument, seg, typ string) instrument.Instrument {
	return instrument.Instrument{
		BrokerToken:   strconv.Itoa(in.InstrumentToken),
		ExchangeToken: int64(in.ExchangeToken),
		BrokerSymbol:  in.Tradingsymbol,
		Name:          in.Name,
		Segment:       seg,
		Type:          typ,
		Expiry:        dateUTC(in.Expiry.Time),
		StrikePaise:   toPaise(in.StrikePrice),
		TickSizePaise: toPaise(in.TickSize),
		LotSize:       int64(in.LotSize),
	}
}

// segment maps Kite's exchange and segment to the platform segment; false
// means the row has none. NSE/BSE cash, their F&O and indices only: CDS is
// left out (its ₹0.0025 tick doesn't fit in paise), and so is MCX. Which of
// these are synced is the instrument package's choice (keptSegments).
func segment(in kiteconnect.Instrument) (string, bool) {
	if in.Segment == "INDICES" {
		switch in.Exchange {
		case "NSE":
			return instrument.SegmentNseIndex, true
		case "BSE":
			return instrument.SegmentBseIndex, true
		}
		return "", false
	}

	switch in.Exchange {
	case "NSE":
		return instrument.SegmentNseEq, true
	case "BSE":
		return instrument.SegmentBseEq, true
	case "NFO":
		return instrument.SegmentNseFo, true
	case "BFO":
		return instrument.SegmentBseFo, true
	}
	return "", false
}

// instrumentType maps Kite's instrument type to the platform type; false
// means a type we don't sync. Kite lists indices as EQ, so seg decides those,
// and every NSE series as EQ, so NSE rows with a series suffix are skipped.
func instrumentType(in kiteconnect.Instrument, seg string) (string, bool) {
	if seg == instrument.SegmentNseIndex || seg == instrument.SegmentBseIndex {
		return instrument.TypeIndex, true
	}
	switch in.InstrumentType {
	case "EQ":
		if seg == instrument.SegmentNseEq && hasSeries(in.Tradingsymbol) {
			return "", false
		}
		return instrument.TypeEq, true
	case "FUT":
		return instrument.TypeFut, true
	case "CE":
		return instrument.TypeCE, true
	case "PE":
		return instrument.TypePE, true
	}
	return "", false
}

// hasSeries reports whether an NSE tradingsymbol ends in a series suffix,
// "-" and two letters or digits: Kite lists every series but EQ that way
// ("656KA30-SG" state loan, "FELIX-SM" SME, "BANKA-BE" trade-to-trade) and
// has no series column. Symbols with a longer hyphenated ending, such as
// "BAJAJ-AUTO", are EQ.
func hasSeries(symbol string) bool {
	i := strings.LastIndexByte(symbol, '-')
	return i >= 0 && len(symbol)-i-1 == 2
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
