// Package instrument keeps today's tradable instruments in Postgres, replaced
// daily from the broker's Fetcher.
package instrument

import (
	"context"
	"time"
)

// Instrument is one tradable contract. Prices are in paise.
type Instrument struct {
	Token         int64 // broker's instrument_token; the ticker websocket uses it
	ExchangeToken int64
	Exchange      string // NSE, BSE, NFO, BFO
	Symbol        string // tradingsymbol, e.g. "INFY", "NIFTY26NOVFUT"
	Name          string
	Segment       string
	Type          string    // EQ, FUT, CE, PE, INDEX
	Expiry        time.Time // a date (midnight UTC); zero when there is none
	StrikePaise   int64
	TickSizePaise int64
	LotSize       int64
}

// Fetcher downloads today's instruments from a broker.
type Fetcher func(ctx context.Context) ([]Instrument, error)
