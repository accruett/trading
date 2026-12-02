//go:build integration

package candle

import (
	"context"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

// TestListCandles: one instrument and timeframe, newest first, before and
// limit applied, the current bucket marked forming.
func TestListCandles(t *testing.T) {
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
		VALUES ('NSE_EQ', -3, 'CANDLEAPITEST', 'EQ', 5, 1)
		ON CONFLICT (segment, exchange_token, expiry) DO UPDATE SET lot_size = 1
		RETURNING id`).Scan(&id); err != nil {
		t.Fatalf("insert instrument: %v", err)
	}
	cleanup := func() { _, _ = pool.Exec(context.Background(), `DELETE FROM candles WHERE instrument_id = $1`, id) }
	cleanup()
	t.Cleanup(cleanup)

	at := func(h, m int) time.Time { return time.Date(2026, 11, 25, h, m, 0, 0, config.IST) }
	var msgs []Message
	for i, start := range []time.Time{at(9, 15), at(9, 16), at(9, 17)} {
		p := int64(100_00 + i)
		msgs = append(msgs, Message{TimeFrame: TF1m, Candle: Candle{InstrumentID: id, StartAt: start,
			OpenPaise: p, HighPaise: p, LowPaise: p, ClosePaise: p, Volume: int64(i)}})
	}
	msgs = append(msgs, Message{TimeFrame: TF5m, Candle: Candle{InstrumentID: id, StartAt: at(9, 15), OpenPaise: 1}})
	if err := upsertAll(ctx, q, msgs); err != nil {
		t.Fatalf("upsertAll: %v", err)
	}

	h := &handler{queries: q, now: func() time.Time { return at(9, 17).Add(30 * time.Second) }}
	list := func(query url.Values) []candleResponse {
		t.Helper()
		code, body := get(t, h, query.Encode())
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", query.Encode(), code, body)
		}
		var resp struct {
			Candles []candleResponse `json:"candles"`
		}
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatalf("decode %s: %v", body, err)
		}
		return resp.Candles
	}
	starts := func(cs []candleResponse) []string {
		out := make([]string, 0, len(cs))
		for _, c := range cs {
			out = append(out, c.StartAt.In(config.IST).Format("15:04"))
		}
		return out
	}

	base := func() url.Values {
		return url.Values{"instrument_id": {strconv.FormatInt(id, 10)}, "timeframe": {"1m"}}
	}

	all := list(base())
	if got := starts(all); !slices.Equal(got, []string{"09:17", "09:16", "09:15"}) {
		t.Errorf("newest first = %v", got)
	}
	if !all[0].Forming || all[1].Forming || all[2].Forming {
		t.Errorf("forming = %v %v %v, want only 09:17", all[0].Forming, all[1].Forming, all[2].Forming)
	}
	if all[0].ClosePaise != 100_02 || all[0].Volume != 2 {
		t.Errorf("09:17 = %+v", all[0])
	}

	v := base()
	v.Set("before", at(9, 17).Format(time.RFC3339))
	v.Set("limit", "1")
	if got := starts(list(v)); !slices.Equal(got, []string{"09:16"}) {
		t.Errorf("before 09:17, limit 1 = %v", got)
	}

	v = base()
	v.Set("timeframe", "5m")
	if got := starts(list(v)); !slices.Equal(got, []string{"09:15"}) {
		t.Errorf("5m = %v", got)
	}

	v = base()
	v.Set("timeframe", "1h")
	if got := list(v); got == nil || len(got) != 0 {
		t.Errorf("1h = %v, want []", got)
	}
}
