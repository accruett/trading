//go:build integration

package candle

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"os"
	"sync"
	"testing"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/instrument"
)

// TestSyncHistory: each timeframe is fetched from the day it was last
// synced to, or lookbackDays back when never synced, whatever candles
// live ticks stored since. The broker's candles overwrite the stored ones,
// today's tick-built 1d candle included. A rejected request (5m here) is
// skipped, not the end of the run, and only stored candles count as a sync.
func TestSyncHistory(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)
	q := db.New(pool)

	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO instruments
		(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
		VALUES ('NSE_EQ', -2, 'HISTORYTEST', 'EQ', 5, 1)
		ON CONFLICT (segment, exchange_token, expiry) DO UPDATE SET lot_size = 1
		RETURNING id`).Scan(&id); err != nil {
		t.Fatalf("insert instrument: %v", err)
	}
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM candles WHERE instrument_id = $1`, id)
		_, _ = pool.Exec(context.Background(), `DELETE FROM candle_syncs WHERE instrument_id = $1`, id)
	}
	cleanup()
	t.Cleanup(cleanup)

	at := func(day, h, m int) time.Time { return time.Date(2026, 11, day, h, m, 0, 0, config.IST) }
	now := at(24, 16, 0)
	for _, r := range []struct {
		tf    string
		start time.Time
	}{
		{"1m", at(23, 15, 29)}, // live candles after the last sync: not where 1m starts
		{"1d", at(23, 0, 0)},   // a live candle, but 1d was never synced: full look-back
		{"1d", at(24, 0, 0)},   // today's tick-built candle, overwritten below
	} {
		if _, err := pool.Exec(ctx, `INSERT INTO candles (instrument_id, timeframe, start_at,
			open_paise, high_paise, low_paise, close_paise, volume) VALUES ($1, $2, $3, 1, 1, 1, 1, 1)`,
			id, r.tf, r.start); err != nil {
			t.Fatalf("insert %s %s: %v", r.tf, r.start, err)
		}
	}

	lastSync := at(20, 15, 29)
	if err := q.SaveCandleSync(ctx, db.SaveCandleSyncParams{InstrumentID: id, Timeframe: "1m", SyncedFrom: at(10, 0, 0), SyncedTo: lastSync}); err != nil {
		t.Fatalf("SaveCandleSync: %v", err)
	}

	var mu sync.Mutex
	froms := map[TimeFrame]time.Time{}
	fetch := func(_ context.Context, token string, tf TimeFrame, from, to time.Time) ([]Candle, error) {
		if token != "9999" || !to.Equal(now) {
			t.Errorf("fetch token %q to %s, want 9999 to %s", token, to, now)
		}
		mu.Lock()
		froms[tf] = from
		mu.Unlock()
		if tf == TF5m {
			return nil, fmt.Errorf("kite history: %w: invalid token", ErrHistoryRejected)
		}
		if tf != TF1d {
			return nil, nil
		}
		return []Candle{{StartAt: at(24, 0, 0), OpenPaise: 100, HighPaise: 200, LowPaise: 50, ClosePaise: 150, Volume: 7}}, nil
	}
	tm := instrument.NewTokenMap(q, "zerodha")
	tm.Set([]db.ListBrokerInstrumentsRow{{BrokerToken: "9999", InstrumentID: id}})

	if err := syncHistory(ctx, q, fetch, tm, []db.UniverseHistoryRow{{InstrumentID: id}}, now, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
		t.Fatalf("syncHistory: %v", err)
	}

	today := at(24, 0, 0)
	for tf, want := range map[TimeFrame]time.Time{
		TF1m:  at(20, 0, 0),
		TF5m:  today.AddDate(0, 0, -365),
		TF15m: today.AddDate(0, 0, -365),
		TF1h:  today.AddDate(0, 0, -2*365),
		TF1d:  today.AddDate(0, 0, -10*365), // live candles are no sync
	} {
		if got := froms[tf]; !got.Equal(want) {
			t.Errorf("%s fetched from %s, want %s", tf, got, want)
		}
	}

	// 1d got candles: synced to the newest, not to now. 1m got none: unchanged. 5m was rejected.
	for tf, want := range map[TimeFrame]time.Time{TF1d: at(24, 0, 0), TF1m: lastSync} {
		got, err := q.GetCandleSync(ctx, db.GetCandleSyncParams{InstrumentID: id, Timeframe: tf.String()})
		if err != nil || !got.SyncedTo.Equal(want) {
			t.Errorf("%s synced to %s, %v; want %s", tf, got.SyncedTo, err, want)
		}
	}
	if _, err := q.GetCandleSync(ctx, db.GetCandleSyncParams{InstrumentID: id, Timeframe: "5m"}); !errors.Is(err, pgx.ErrNoRows) {
		t.Errorf("rejected 5m sync: err %v, want no row", err)
	}

	var open, high, low, closeP, volume int64
	if err := pool.QueryRow(ctx, `SELECT open_paise, high_paise, low_paise, close_paise, volume
		FROM candles WHERE instrument_id = $1 AND timeframe = '1d' AND start_at = $2`, id, today).
		Scan(&open, &high, &low, &closeP, &volume); err != nil {
		t.Fatalf("select 1d: %v", err)
	}
	if open != 100 || high != 200 || low != 50 || closeP != 150 || volume != 7 {
		t.Errorf("1d = %d %d %d %d %d, want the broker's 100 200 50 150 7", open, high, low, closeP, volume)
	}
}

// TestSyncHistoryFrom: a chosen day before everything synced is fetched from
// once, however often the sync runs; a later one changes nothing. One the
// broker rejects does not stop the usual sync.
func TestSyncHistoryFrom(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)
	q := db.New(pool)

	const token = 900000306
	cleanup := func() {
		for _, table := range []string{"candles", "candle_syncs", "universe_instruments"} {
			_, _ = pool.Exec(context.Background(), `DELETE FROM `+table+` WHERE instrument_id IN
				(SELECT id FROM instruments WHERE exchange_token = $1)`, token)
		}
		_, _ = pool.Exec(context.Background(), `DELETE FROM instruments WHERE exchange_token = $1`, token)
	}
	cleanup()
	t.Cleanup(cleanup)
	var id int64
	if err := pool.QueryRow(ctx, `INSERT INTO instruments
		(segment, exchange_token, tradingsymbol, instrument_type, tick_size_paise, lot_size)
		VALUES ('NSE_EQ', $1, 'ZZHISTORYFROM', 'EQ', 5, 1) RETURNING id`, token).Scan(&id); err != nil {
		t.Fatalf("insert instrument: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO universe_instruments (instrument_id) VALUES ($1)`, id); err != nil {
		t.Fatalf("add to universe: %v", err)
	}
	tm := instrument.NewTokenMap(q, "zerodha")
	tm.Set([]db.ListBrokerInstrumentsRow{{BrokerToken: "9999", InstrumentID: id}})

	now := time.Date(2026, 11, 24, 16, 0, 0, 0, config.IST)
	today := time.Date(2026, 11, 24, 0, 0, 0, 0, config.IST)
	day := func(year, month, day int) time.Time {
		return time.Date(year, time.Month(month), day, 0, 0, 0, 0, config.IST)
	}
	for _, step := range []struct {
		name   string
		choose string // history_from; "" for NULL
		from1m time.Time
		from1d time.Time
	}{
		{"never synced, a day inside the default", "2026-11-01", today.AddDate(0, 0, -60), today.AddDate(0, 0, -3650)},
		{"synced, nothing chosen", "", today, today},
		{"a day before 1m, not before 1d", "2021-01-01", day(2021, 1, 1), today},
		{"the same day again", "2021-01-01", today, today},
		{"a later day", "2023-01-01", today, today},
		{"a day the broker rejects", "2010-01-01", today, today},
		{"a day before both", "2015-01-01", day(2015, 1, 1), day(2015, 1, 1)},
		{"nothing chosen again", "", today, today},
	} {
		if _, err := pool.Exec(ctx, `UPDATE universe_instruments SET history_from = NULLIF($2, '')::date
			WHERE instrument_id = $1`, id, step.choose); err != nil {
			t.Fatalf("%s: set history_from: %v", step.name, err)
		}
		all, err := q.UniverseHistory(ctx)
		if err != nil {
			t.Fatalf("%s: UniverseHistory: %v", step.name, err)
		}
		var universe []db.UniverseHistoryRow // only the test's, whatever else the database holds
		for _, u := range all {
			if u.InstrumentID == id {
				universe = append(universe, u)
			}
		}

		froms := map[TimeFrame]time.Time{}
		fetch := func(_ context.Context, _ string, tf TimeFrame, from, _ time.Time) ([]Candle, error) {
			if from.Year() == 2010 {
				return nil, fmt.Errorf("kite history: %w: too old", ErrHistoryRejected)
			}
			froms[tf] = from
			return []Candle{{StartAt: today, OpenPaise: 1, HighPaise: 1, LowPaise: 1, ClosePaise: 1}}, nil
		}
		if err := syncHistory(ctx, q, fetch, tm, universe, now, slog.New(slog.NewTextHandler(io.Discard, nil))); err != nil {
			t.Fatalf("%s: syncHistory: %v", step.name, err)
		}
		if !froms[TF1m].Equal(step.from1m) || !froms[TF1d].Equal(step.from1d) {
			t.Errorf("%s: 1m from %s, 1d from %s; want %s and %s", step.name, froms[TF1m], froms[TF1d], step.from1m, step.from1d)
		}
	}
}
