//go:build integration

package instrument_test

import (
	"context"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/instrument"
)

func TestStoreReplace(t *testing.T) {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	ctx := context.Background()

	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)
	// Replace empties the table; marketd refills it on its next sync.
	t.Cleanup(func() { _, _ = pool.Exec(context.Background(), `DELETE FROM instruments`) })

	store := instrument.NewStore(pool)
	a := instrument.Instrument{
		Token: 1, ExchangeToken: 11, Exchange: "NSE", Symbol: "TEST-A", Name: "TEST A",
		Segment: "NSE", Type: "EQ", TickSizePaise: 5, LotSize: 1,
	}
	b := instrument.Instrument{
		Token: 2, ExchangeToken: 22, Exchange: "NFO", Symbol: "TEST26NOV100CE", Name: "TEST",
		Segment: "NFO-OPT", Type: "CE", Expiry: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC),
		StrikePaise: 10000, TickSizePaise: 5, LotSize: 75,
	}
	c := instrument.Instrument{
		Token: 3, ExchangeToken: 33, Exchange: "BSE", Symbol: "TEST-C", Name: "TEST C",
		Segment: "BSE", Type: "EQ", TickSizePaise: 1, LotSize: 1,
	}

	if err := store.Replace(ctx, []instrument.Instrument{a, b}); err != nil {
		t.Fatalf("Replace 1: %v", err)
	}
	if err := store.Replace(ctx, []instrument.Instrument{b, c}); err != nil {
		t.Fatalf("Replace 2: %v", err)
	}

	// only the second set is left: a is gone, b is not duplicated
	var tokens []int64
	rows, err := pool.Query(ctx, `SELECT instrument_token FROM instruments ORDER BY instrument_token`)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var tok int64
		if err := rows.Scan(&tok); err != nil {
			t.Fatal(err)
		}
		tokens = append(tokens, tok)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if want := []int64{2, 3}; !slices.Equal(tokens, want) {
		t.Errorf("tokens = %v, want %v", tokens, want)
	}

	// b round-trips, expiry date included
	var got instrument.Instrument
	if err := pool.QueryRow(ctx, `
                  SELECT instrument_token, exchange_token, exchange, tradingsymbol, name, segment,
                         instrument_type, expiry, strike_paise, tick_size_paise, lot_size
                  FROM instruments WHERE instrument_token = 2`,
	).Scan(&got.Token, &got.ExchangeToken, &got.Exchange, &got.Symbol, &got.Name, &got.Segment,
		&got.Type, &got.Expiry, &got.StrikePaise, &got.TickSizePaise, &got.LotSize); err != nil {
		t.Fatalf("select b: %v", err)
	}
	if got != b {
		t.Errorf("b = %+v\nwant %+v", got, b)
	}

	// a zero Expiry is stored as NULL
	var isNull bool
	if err := pool.QueryRow(ctx, `SELECT expiry IS NULL FROM instruments WHERE instrument_token = 3`).Scan(&isNull); err != nil {
		t.Fatal(err)
	}
	if !isNull {
		t.Error("c.expiry is not NULL")
	}
}
