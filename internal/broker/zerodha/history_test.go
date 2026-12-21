package zerodha

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	kiteconnect "github.com/zerodha/gokiteconnect/v4"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/market/candle"
)

func istAt(day, h int) time.Time {
	return time.Date(2026, 11, day, h, 0, 0, 0, config.IST)
}

func TestChunks(t *testing.T) {
	from := time.Date(2026, 1, 1, 0, 0, 0, 0, config.IST)
	to := from.AddDate(0, 0, 150) // 151 calendar days

	got := chunks(from, to, 60)

	want := []timeRange{
		{from, from.AddDate(0, 0, 59)},
		{from.AddDate(0, 0, 59).Add(time.Second), from.AddDate(0, 0, 118).Add(time.Second)},
		{from.AddDate(0, 0, 118).Add(2 * time.Second), to},
	}
	if len(got) != len(want) {
		t.Fatalf("chunks = %d %+v, want %d", len(got), got, len(want))
	}
	for i := range want {
		if !got[i].from.Equal(want[i].from) || !got[i].to.Equal(want[i].to) {
			t.Errorf("chunk %d = %s – %s, want %s – %s", i, got[i].from, got[i].to, want[i].from, want[i].to)
		}
	}

	if got := chunks(to, from, 60); len(got) != 0 {
		t.Errorf("chunks with from after to = %+v, want none", got)
	}
}

// fakeKiteHistory serves body with code for every request and records each request's URL.
func fakeKiteHistory(t *testing.T, code int, body string) (newClient func(context.Context) (*kiteconnect.Client, error), urls func() []string) {
	t.Helper()
	var mu sync.Mutex
	var seen []string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		mu.Lock()
		seen = append(seen, r.URL.String())
		mu.Unlock()
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(code)
		_, _ = w.Write([]byte(body))
	}))
	t.Cleanup(srv.Close)

	newClient = func(context.Context) (*kiteconnect.Client, error) {
		kc := kiteconnect.New("key")
		kc.SetBaseURI(srv.URL)
		kc.SetAccessToken("token")
		return kc, nil
	}
	urls = func() []string {
		mu.Lock()
		defer mu.Unlock()
		return append([]string(nil), seen...)
	}
	return newClient, urls
}

func TestHistoryFetcher(t *testing.T) {
	newClient, urls := fakeKiteHistory(t, http.StatusOK, `{"status":"success","data":{"candles":[
		["2026-11-24T00:00:00+0530", 1234.5, 1250.05, 1220.1, 0.29, 1500000]
	]}}`)
	fetch := historyFetcher(newClient)

	// UTC in, so the request must still carry IST wall times.
	got, err := fetch(context.Background(), "408065", candle.TF1d, istAt(24, 0).UTC(), istAt(24, 16).UTC())
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}

	// Rupees to paise with rounding (0.29 is 28.99… in float64).
	want := candle.Candle{
		StartAt:   istAt(24, 0),
		OpenPaise: 123450, HighPaise: 125005, LowPaise: 122010, ClosePaise: 29, Volume: 1500000,
	}
	if len(got) != 1 || !got[0].StartAt.Equal(want.StartAt) {
		t.Fatalf("candles = %+v, want [%+v]", got, want)
	}
	got[0].StartAt = want.StartAt // compared above
	if got[0] != want {
		t.Errorf("candles = %+v, want [%+v]", got, want)
	}

	u := urls()
	if len(u) != 1 {
		t.Fatalf("requests = %v, want 1", u)
	}
	for _, part := range []string{
		"/instruments/historical/408065/day?",
		"from=2026-11-24+00%3A00%3A00",
		"to=2026-11-24+16%3A00%3A00",
	} {
		if !strings.Contains(u[0], part) {
			t.Errorf("request %s, want it to contain %s", u[0], part)
		}
	}
}

func TestHistoryFetcherSplitsLongRanges(t *testing.T) {
	newClient, urls := fakeKiteHistory(t, http.StatusOK, `{"status":"success","data":{"candles":[]}}`)
	fetch := historyFetcher(newClient)

	// 1m allows 60 days per request: 70 days take two.
	from := istAt(1, 0)
	start := time.Now()
	if _, err := fetch(context.Background(), "1", candle.TF1m, from, from.AddDate(0, 0, 70)); err != nil {
		t.Fatalf("fetch: %v", err)
	}

	u := urls()
	if len(u) != 2 || !strings.Contains(u[0], "/minute?") {
		t.Fatalf("requests = %v, want 2 for interval minute", u)
	}
	if elapsed := time.Since(start); elapsed < historyGap {
		t.Errorf("two requests took %s, want at least historyGap (%s) between them", elapsed, historyGap)
	}
}

func TestHistoryFetcherPlanError(t *testing.T) {
	newClient, _ := fakeKiteHistory(t, http.StatusForbidden,
		`{"status":"error","error_type":"PermissionException","message":"Insufficient permission for that call."}`)
	fetch := historyFetcher(newClient)

	_, err := fetch(context.Background(), "1", candle.TF1d, istAt(24, 0), istAt(24, 16))
	if err == nil || !strings.Contains(err.Error(), "paid Kite Connect plan") {
		t.Errorf("err = %v, want it to name the paid Kite Connect plan", err)
	}
}

func TestHistoryFetcherInputErrorIsRejected(t *testing.T) {
	newClient, _ := fakeKiteHistory(t, http.StatusBadRequest,
		`{"status":"error","error_type":"InputException","message":"invalid token"}`)
	fetch := historyFetcher(newClient)

	_, err := fetch(context.Background(), "1", candle.TF1d, istAt(24, 0), istAt(24, 16))
	if !errors.Is(err, candle.ErrHistoryRejected) {
		t.Errorf("err = %v, want candle.ErrHistoryRejected", err)
	}
}
