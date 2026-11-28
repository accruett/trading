//go:build integration

package logs

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"slices"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

func TestListFilters(t *testing.T) {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)
	q := db.New(pool)

	// Services of their own, so the test only sees (and removes) its rows.
	svc := fmt.Sprintf("logtest-%d", time.Now().UnixNano())
	other := svc + "-other"
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM logs WHERE service = ANY($1)`, []string{svc, other})
	})
	at := func(minute int) time.Time { return time.Date(2026, 11, 28, 4, minute, 0, 0, time.UTC) }
	if _, err := q.InsertLogs(ctx, []db.InsertLogsParams{
		{LoggedAt: at(0), Service: svc, Level: "DEBUG", Msg: "d", Attrs: []byte(`{}`)},
		{LoggedAt: at(1), Service: svc, Level: "INFO", Msg: "nats connected", Attrs: []byte(`{"component":"nats-client"}`)},
		{LoggedAt: at(2), Service: svc, Level: "WARN", Msg: "w", Attrs: []byte(`{"err":"Kite Timeout"}`)},
		{LoggedAt: at(3), Service: svc, Level: "ERROR", Msg: "e", Attrs: []byte(`{}`)},
		{LoggedAt: at(4), Service: other, Level: "ERROR", Msg: "e", Attrs: []byte(`{}`)},
	}); err != nil {
		t.Fatalf("InsertLogs: %v", err)
	}

	h := &handler{queries: q}
	msgs := func(query url.Values) []string {
		t.Helper()
		code, body := get(t, h, query.Encode())
		if code != http.StatusOK {
			t.Fatalf("%s: %d %s", query.Encode(), code, body)
		}
		var resp struct {
			Logs []logResponse `json:"logs"`
		}
		if err := json.Unmarshal([]byte(body), &resp); err != nil {
			t.Fatalf("decode %s: %v", body, err)
		}
		out := make([]string, 0, len(resp.Logs))
		for _, l := range resp.Logs {
			out = append(out, l.Level+":"+l.Msg)
		}
		return out
	}

	for name, tc := range map[string]struct {
		query url.Values
		want  []string
	}{
		"service, newest first": {url.Values{"service": {svc}}, []string{"ERROR:e", "WARN:w", "INFO:nats connected", "DEBUG:d"}},
		"minimum level":         {url.Values{"service": {svc}, "level": {"warn"}}, []string{"ERROR:e", "WARN:w"}},
		"search in msg":         {url.Values{"service": {svc}, "q": {"NATS"}}, []string{"INFO:nats connected"}},
		"search in attrs":       {url.Values{"service": {svc}, "q": {"kite timeout"}}, []string{"WARN:w"}},
		"search key=value":      {url.Values{"service": {svc}, "q": {"component=nats-client"}}, []string{"INFO:nats connected"}},
		"empty level":           {url.Values{"service": {svc}, "level": {""}}, []string{"ERROR:e", "WARN:w", "INFO:nats connected", "DEBUG:d"}},
		"before":                {url.Values{"service": {svc}, "before": {at(2).Format(time.RFC3339)}}, []string{"INFO:nats connected", "DEBUG:d"}},
		"limit":                 {url.Values{"service": {svc}, "limit": {"1"}}, []string{"ERROR:e"}},
	} {
		if got := msgs(tc.query); !slices.Equal(got, tc.want) {
			t.Errorf("%s: got %v, want %v", name, got, tc.want)
		}
	}
}
