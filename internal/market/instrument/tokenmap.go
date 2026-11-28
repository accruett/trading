package instrument

import (
	"context"
	"fmt"
	"sync/atomic"

	"github.com/accruett/trading/internal/db"
)

// tokens is one immutable snapshot of a broker's mappings, both directions.
type tokens struct {
	toID    map[string]int64
	toToken map[int64]string
}

// TokenMap maps one broker's tokens to platform instrument ids and back, in
// memory. Load swaps in a fresh snapshot whole, so lookups take no lock and
// are safe on the tick path while a reload runs.
type TokenMap struct {
	broker string
	q      *db.Queries
	cur    atomic.Pointer[tokens]
}

// NewTokenMap returns an empty TokenMap for broker; lookups find nothing
// until the first Load.
func NewTokenMap(q *db.Queries, broker string) *TokenMap {
	tm := &TokenMap{broker: broker, q: q}
	tm.cur.Store(&tokens{})
	return tm
}

// Load reads broker's mappings from broker_instruments and swaps them in.
func (tm *TokenMap) Load(ctx context.Context) error {
	rows, err := tm.q.ListBrokerInstruments(ctx, tm.broker)
	if err != nil {
		return fmt.Errorf("load %s tokens: %w", tm.broker, err)
	}
	tm.Set(rows)
	return nil
}

// Set replaces the mappings with rows.
func (tm *TokenMap) Set(rows []db.ListBrokerInstrumentsRow) {
	t := &tokens{
		toID:    make(map[string]int64, len(rows)),
		toToken: make(map[int64]string, len(rows)),
	}
	for _, r := range rows {
		t.toID[r.BrokerToken] = r.InstrumentID
		t.toToken[r.InstrumentID] = r.BrokerToken
	}
	tm.cur.Store(t)
}

// ID returns the platform id of the broker's token.
func (tm *TokenMap) ID(token string) (int64, bool) {
	id, ok := tm.cur.Load().toID[token]
	return id, ok
}

// Token returns the broker's token for platform id.
func (tm *TokenMap) Token(id int64) (string, bool) {
	t, ok := tm.cur.Load().toToken[id]
	return t, ok
}
