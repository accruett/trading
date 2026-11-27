package instrument

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/accruett/trading/internal/db"
)

// Store writes the instruments and broker_instruments tables.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore returns a Store on pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// SyncResult is what Sync noticed but did not stop for; the caller logs it.
type SyncResult struct {
	Duplicates []Instrument // dump rows skipped: same natural key as an earlier row
	Renamed    []Rename     // existing rows whose tradingsymbol changed
}

// Rename is an existing platform row whose tradingsymbol changed in a sync.
// For the same contract that is unexpected: it can mean the exchange reused
// the token for a different listing, and the id now points at it.
type Rename struct {
	ID       int64
	Old, New string
}

// Sync applies broker's fresh dump in one transaction: platform rows are
// upserted (ids never change, rows are never deleted), then broker's token
// mappings are deleted and rebuilt from list. Readers see either the old
// mappings or the new ones, never none. Rows repeating a natural key are
// skipped, since they would map one instrument twice.
func (s *Store) Sync(ctx context.Context, list []Instrument, broker string) (SyncResult, error) {
	list, dups := dedup(list)
	res := SyncResult{Duplicates: dups}

	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		q := db.New(tx)

		ids, renamed, err := upsert(ctx, q, list)
		if err != nil {
			return err
		}
		res.Renamed = renamed
		if err := q.DeleteBrokerInstruments(ctx, broker); err != nil {
			return fmt.Errorf("delete broker_instruments: %w", err)
		}
		rows := make([]db.InsertBrokerInstrumentsParams, len(list))
		for i, in := range list {
			rows[i] = db.InsertBrokerInstrumentsParams{
				Broker:       broker,
				BrokerToken:  in.BrokerToken,
				InstrumentID: ids[i],
				BrokerSymbol: in.BrokerSymbol,
			}
		}
		if _, err := q.InsertBrokerInstruments(ctx, rows); err != nil {
			return fmt.Errorf("insert broker_instruments: %w", err)
		}
		return nil
	})
	if err != nil {
		return SyncResult{}, fmt.Errorf("sync %s instruments: %w", broker, err)
	}
	return res, nil
}

// naturalKey identifies a platform instrument across brokers.
type naturalKey struct {
	segment       string
	exchangeToken int64
	expiry        time.Time
}

// dedup keeps the first instrument for each natural key and returns the
// rest as dups.
func dedup(list []Instrument) (kept, dups []Instrument) {
	seen := make(map[naturalKey]bool, len(list))
	kept = make([]Instrument, 0, len(list))
	for _, in := range list {
		k := naturalKey{in.Segment, in.ExchangeToken, in.Expiry}
		if seen[k] {
			dups = append(dups, in)
			continue
		}
		seen[k] = true
		kept = append(kept, in)
	}
	return kept, dups
}

// upsert finds or creates the platform row for each instrument and returns
// their ids in list order, plus the existing rows whose symbol changed.
func upsert(ctx context.Context, q *db.Queries, list []Instrument) ([]int64, []Rename, error) {
	params := make([]db.UpsertInstrumentsParams, len(list))
	for i, in := range list {
		params[i] = db.UpsertInstrumentsParams{
			Segment:        in.Segment,
			ExchangeToken:  in.ExchangeToken,
			Expiry:         expiry(in.Expiry),
			Tradingsymbol:  in.BrokerSymbol,
			Name:           in.Name,
			InstrumentType: in.Type,
			StrikePaise:    in.StrikePaise,
			TickSizePaise:  in.TickSizePaise,
			LotSize:        in.LotSize,
		}
	}

	ids := make([]int64, len(list))
	var renamed []Rename
	var firstErr error
	results := q.UpsertInstruments(ctx, params)
	results.QueryRow(func(i int, row db.UpsertInstrumentsRow, err error) {
		if err != nil {
			if firstErr == nil {
				firstErr = fmt.Errorf("upsert instrument %s: %w", list[i].BrokerSymbol, err)
			}
			return
		}
		ids[i] = row.ID
		if row.OldSymbol != "" && row.OldSymbol != list[i].BrokerSymbol {
			renamed = append(renamed, Rename{ID: row.ID, Old: row.OldSymbol, New: list[i].BrokerSymbol})
		}
	})
	if err := results.Close(); err != nil && firstErr == nil {
		firstErr = fmt.Errorf("upsert instruments: %w", err)
	}
	return ids, renamed, firstErr
}

// expiry is t for the DB: nil (NULL) when there is none.
func expiry(t time.Time) *time.Time {
	if t.IsZero() {
		return nil
	}
	return &t
}
