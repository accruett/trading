// Package instrument keeps today's tradable instruments (stocks, indices,
// futures, options) in Postgres. marketd replaces the whole set once a day
// from the broker. Broker-specific code implements Fetcher; this package
// imports no broker SDK.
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
