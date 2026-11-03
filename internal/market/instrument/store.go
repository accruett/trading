package instrument

import (
	"context"
	"fmt"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"
)

// columns is the COPY column order; row must return values in the same
// order. synced_at is left to its DB default.
var columns = []string{
	"instrument_token", "exchange_token", "exchange", "tradingsymbol", "name",
	"segment", "instrument_type", "expiry", "strike_paise", "tick_size_paise", "lot_size",
}

// Store writes the instruments table. Replace uses COPY (hand-written pgx)
// because a sync is ~66k rows.
type Store struct {
	pool *pgxpool.Pool
}

// NewStore returns a Store on pool.
func NewStore(pool *pgxpool.Pool) *Store {
	return &Store{pool: pool}
}

// Replace swaps the whole table for list in one transaction, so readers see
// either the old set or the new one, never an empty table.
func (s *Store) Replace(ctx context.Context, list []Instrument) error {
	err := pgx.BeginFunc(ctx, s.pool, func(tx pgx.Tx) error {
		if _, err := tx.Exec(ctx, `DELETE FROM instruments`); err != nil {
			return fmt.Errorf("delete old: %w", err)
		}
		rows := pgx.CopyFromSlice(len(list), func(i int) ([]any, error) {
			return row(list[i]), nil
		})
		if _, err := tx.CopyFrom(ctx, pgx.Identifier{"instruments"}, columns, rows); err != nil {
			return fmt.Errorf("copy: %w", err)
		}
		return nil
	})
	if err != nil {
		return fmt.Errorf("replace instruments: %w", err)
	}

	return nil
}

// row is one instrument as COPY values, in columns order.
func row(in Instrument) []any {
	var expiry any // nil is stored as NULL
	if !in.Expiry.IsZero() {
		expiry = in.Expiry
	}
	return []any{
		in.Token, in.ExchangeToken, in.Exchange, in.Symbol, in.Name,
		in.Segment, in.Type, expiry, in.StrikePaise, in.TickSizePaise, in.LotSize,
	}
}
