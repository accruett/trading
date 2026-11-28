// Package instrument keeps the platform's instruments in Postgres: one row
// per contract with our own id, and each broker's token mapped onto it,
// synced daily from the broker's Fetcher.
package instrument

import (
	"context"
	"time"
)

// Platform instrument types; each broker package maps its own onto these.
const (
	TypeEq    = "EQ"
	TypeIndex = "INDEX"
	TypeFut   = "FUT"
	TypeCE    = "CE"
	TypePE    = "PE"
)

// Platform segments. Each broker package translates its own exchange and
// segment codes into these; tables and matching only see these values.
const (
	SegmentNseEq    = "NSE_EQ"
	SegmentNseFo    = "NSE_FO"
	SegmentBseEq    = "BSE_EQ"
	SegmentBseFo    = "BSE_FO"
	SegmentNseIndex = "NSE_INDEX"
	SegmentBseIndex = "BSE_INDEX"
)

// Instrument is one contract in a broker's dump. Segment, ExchangeToken and
// Expiry identify the platform row; BrokerToken and BrokerSymbol are the
// broker's own. Prices are in paise.
type Instrument struct {
	BrokerToken   string // the broker's id, e.g. Kite "738561"
	BrokerSymbol  string // the broker's tradingsymbol, e.g. "INFY", "NIFTY26NOVFUT"
	Segment       string // platform segment: SegmentNseEq, ...
	ExchangeToken int64
	Expiry        time.Time // a date (midnight UTC); zero when there is none
	Name          string
	Type          string // platform type: TypeEq, TypeIndex, ...
	StrikePaise   int64
	TickSizePaise int64
	LotSize       int64
}

// Fetcher downloads today's instruments from a broker.
type Fetcher func(ctx context.Context) ([]Instrument, error)
