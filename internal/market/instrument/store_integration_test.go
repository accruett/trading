//go:build integration

package instrument_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/instrument"
)

// testBroker keeps the test's mappings apart from real ones.
const testBroker = "integration-test"

func TestStoreSync(t *testing.T) {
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
	// Test rows use exchange tokens no real contract has.
	cleanup := func() {
		bg := context.Background()
		_, _ = pool.Exec(bg, `DELETE FROM broker_instruments WHERE broker = $1`, testBroker)
		_, _ = pool.Exec(bg, `DELETE FROM instruments WHERE exchange_token BETWEEN 900000001 AND 900000003`)
	}
	cleanup()
	t.Cleanup(cleanup)

	store := instrument.NewStore(pool)
	a := instrument.Instrument{
		BrokerToken: "t1", BrokerSymbol: "TEST-A", Segment: instrument.SegmentNseEq, ExchangeToken: 900000001,
		Name: "TEST A", Type: "EQ", TickSizePaise: 5, LotSize: 1,
	}
	b := instrument.Instrument{
		BrokerToken: "t2", BrokerSymbol: "TEST26NOV100CE", Segment: instrument.SegmentNseFo, ExchangeToken: 900000002,
		Expiry: time.Date(2026, 11, 26, 0, 0, 0, 0, time.UTC),
		Name:   "TEST", Type: "CE", StrikePaise: 10000, TickSizePaise: 5, LotSize: 75,
	}
	c := instrument.Instrument{
		BrokerToken: "t3", BrokerSymbol: "TEST-C", Segment: instrument.SegmentBseEq, ExchangeToken: 900000003,
		Name: "TEST C", Type: "EQ", TickSizePaise: 1, LotSize: 1,
	}

	// Day 1: a second row with a's natural key is skipped, not a failed sync.
	aDup := a
	aDup.BrokerToken = "t1-dup"
	res, err := store.Sync(ctx, []instrument.Instrument{a, aDup, b}, testBroker)
	if err != nil {
		t.Fatalf("Sync 1: %v", err)
	}
	if len(res.Duplicates) != 1 || res.Duplicates[0].BrokerToken != "t1-dup" {
		t.Errorf("Sync 1 duplicates = %+v, want only t1-dup", res.Duplicates)
	}
	if len(res.Renamed) != 0 {
		t.Errorf("Sync 1 renamed = %+v, want none (all rows new)", res.Renamed)
	}
	idA, idB := idOf(t, pool, a), idOf(t, pool, b)

	// Day 2: a is no longer listed, b's lot size, token and symbol changed, c is new.
	b.LotSize, b.BrokerToken, b.BrokerSymbol = 65, "t2-new", "TEST26NOV100CE-X"
	res, err = store.Sync(ctx, []instrument.Instrument{b, c}, testBroker)
	if err != nil {
		t.Fatalf("Sync 2: %v", err)
	}
	wantRename := instrument.Rename{ID: idB, Old: "TEST26NOV100CE", New: "TEST26NOV100CE-X"}
	if len(res.Renamed) != 1 || res.Renamed[0] != wantRename {
		t.Errorf("Sync 2 renamed = %+v, want [%+v]", res.Renamed, wantRename)
	}

	// ids are stable and a's platform row survives
	if got := idOf(t, pool, a); got != idA {
		t.Errorf("a id = %d after resync, want %d", got, idA)
	}
	if got := idOf(t, pool, b); got != idB {
		t.Errorf("b id = %d after resync, want %d", got, idB)
	}

	// mappings are exactly today's dump
	want := map[string]int64{"t2-new": idB, "t3": idOf(t, pool, c)}
	got := map[string]int64{}
	rows, err := pool.Query(ctx,
		`SELECT broker_token, instrument_id FROM broker_instruments WHERE broker = $1`, testBroker)
	if err != nil {
		t.Fatal(err)
	}
	for rows.Next() {
		var tok string
		var id int64
		if err := rows.Scan(&tok, &id); err != nil {
			t.Fatal(err)
		}
		got[tok] = id
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(got) != len(want) {
		t.Fatalf("mappings = %v, want %v", got, want)
	}
	for tok, id := range want {
		if got[tok] != id {
			t.Errorf("mapping %s = %d, want %d", tok, got[tok], id)
		}
	}

	// a TokenMap loads the same mappings, both directions
	tm := instrument.NewTokenMap(db.New(pool), testBroker)
	if err := tm.Load(ctx); err != nil {
		t.Fatalf("Load: %v", err)
	}
	for tok, id := range want {
		if got, ok := tm.ID(tok); !ok || got != id {
			t.Errorf("ID(%s) = %d, %v; want %d", tok, got, ok, id)
		}
		if got, ok := tm.Token(id); !ok || got != tok {
			t.Errorf("Token(%d) = %q, %v; want %q", id, got, ok, tok)
		}
	}
	if _, ok := tm.ID("t1"); ok {
		t.Error("ID(t1): a's old token still mapped")
	}

	// b round-trips with its new lot size, expiry date included
	var lot int64
	var expiry time.Time
	if err := pool.QueryRow(ctx, `SELECT lot_size, expiry FROM instruments WHERE id = $1`, idB).
		Scan(&lot, &expiry); err != nil {
		t.Fatalf("select b: %v", err)
	}
	if lot != 65 || !expiry.Equal(b.Expiry) {
		t.Errorf("b lot_size, expiry = %d, %s; want 65, %s", lot, expiry, b.Expiry)
	}
}

// idOf is in's platform id, found by its natural key. A zero Expiry is
// stored as NULL, so this also checks that.
func idOf(t *testing.T, pool *pgxpool.Pool, in instrument.Instrument) int64 {
	t.Helper()
	var expiry *time.Time
	if !in.Expiry.IsZero() {
		expiry = &in.Expiry
	}
	var id int64
	err := pool.QueryRow(context.Background(), `
		SELECT id FROM instruments
		WHERE segment = $1 AND exchange_token = $2 AND expiry IS NOT DISTINCT FROM $3::date`,
		in.Segment, in.ExchangeToken, expiry).Scan(&id)
	if err != nil {
		t.Fatalf("id of %s: %v", in.BrokerSymbol, err)
	}
	return id
}
