//go:build integration

package tools

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

// TestSearchLogs reads records dated in the future, so they are the newest
// whatever else the table holds.
func TestSearchLogs(t *testing.T) {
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
	cleanup := func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM logs WHERE service = 'search-logs-test'`)
	}
	cleanup()
	t.Cleanup(cleanup)

	// Microseconds, so a cursor in whole seconds would skip or repeat records.
	start := time.Now().Add(time.Hour).Truncate(time.Second).Add(123456 * time.Microsecond)
	for i, msg := range []string{"first", "second", "third"} {
		if _, err := pool.Exec(ctx, `INSERT INTO logs (logged_at, service, level, msg, attrs)
			VALUES ($1, 'search-logs-test', 'WARN', $2, '{"err": "boom"}')`,
			start.Add(time.Duration(i)*time.Second), msg); err != nil {
			t.Fatal(err)
		}
	}

	search := func(args string) string {
		t.Helper()
		out, err := SearchLogs(db.New(pool)).Run(ctx, 1, json.RawMessage(args))
		if err != nil {
			t.Fatalf("search_logs %s: %v", args, err)
		}
		return out
	}

	// Records are marked untrusted; the cursor is ours and follows the block.
	want := ist(start.Add(2*time.Second)) + ` WARN search-logs-test: third {"err": "boom"}` + "\n" +
		ist(start.Add(time.Second)) + ` WARN search-logs-test: second {"err": "boom"}` + "\n"
	wantMore := "more: call again with before=" + start.Add(time.Second).In(config.IST).Format(time.RFC3339Nano) + "\n"
	if got, rest := unwrap(t, search(`{"limit": 2}`)); got != want || rest != wantMore {
		t.Errorf("limit 2 =\n%s\nthen %s\nwant\n%s\nthen %s", got, rest, want, wantMore)
	}
	// The next page starts right after the last record of the first.
	_, before, _ := strings.Cut(search(`{"limit": 2}`), "before=")
	if got := search(`{"limit": 1, "before": "` + strings.TrimSpace(before) + `"}`); !strings.Contains(got, ": first ") {
		t.Errorf("second page =\n%s\nwant first", got)
	}
	// Nothing older: no records and no cursor.
	if got := search(`{"before": "2000-01-01T00:00:00Z"}`); got != "No matching log records." {
		t.Errorf("before all records = %q", got)
	}
	// No arguments at all is fine: the defaults apply.
	if got := search(""); !strings.Contains(got, ": first ") {
		t.Errorf("no arguments =\n%s", got)
	}
	// Filters: each one alone leaves only the matching records.
	if _, err := pool.Exec(ctx, `INSERT INTO logs (logged_at, service, level, msg, attrs)
		VALUES ($1, 'search-logs-test', 'INFO', 'fourth', '{"job": "Sync"}')`, start.Add(3*time.Second)); err != nil {
		t.Fatal(err)
	}
	for args, want := range map[string]int{
		`{"service": "search-logs-test"}`:                        4,
		`{"service": "search-logs-test", "level": "warn"}`:       3,
		`{"service": "search-logs-test", "level": "ERROR"}`:      0,
		`{"service": "search-logs-test", "search": "job=sync"}`:  1,
		`{"service": "search-logs-test", "search": "no such x"}`: 0,
	} {
		if got := search(args); strings.Count(got, "search-logs-test:") != want {
			t.Errorf("%s =\n%s\nwant %d records", args, got, want)
		}
	}
	// since includes its own time: second, third and fourth.
	since := start.Add(time.Second).Format(time.RFC3339Nano)
	if got := search(`{"service": "search-logs-test", "since": "` + since + `"}`); strings.Count(got, "search-logs-test:") != 3 {
		t.Errorf("since second =\n%s\nwant 3 records", got)
	}
	// A long line is cut in a long list, but found by its cut-off end and
	// shown in full when few records are asked for.
	if _, err := pool.Exec(ctx, `INSERT INTO logs (logged_at, service, level, msg, attrs)
		VALUES ($1, 'search-logs-test', 'ERROR', 'job panicked', jsonb_build_object('stack', repeat('₹', 1000) || 'the-end'))`,
		start.Add(4*time.Second)); err != nil {
		t.Fatal(err)
	}
	got := search(`{"search": "the-end", "limit": 6}`)
	if !strings.Contains(got, "... (cut: use limit 5 or less for full lines)\n") || strings.Contains(got, "the-end") || !utf8.ValidString(got) {
		t.Errorf("long line, limit 6 =\n%s\nwant it cut, in valid UTF-8", got)
	}
	if got := search(`{"search": "the-end", "limit": 5}`); !strings.Contains(got, "the-end") || strings.Contains(got, "(cut") {
		t.Errorf("long line, limit 5 =\n%s\nwant it in full", got)
	}
	// Blank arguments are no filter: "no records" would be a false answer.
	if got := search(`{"service": "", "level": "", "search": " "}`); !strings.Contains(got, ": fourth ") {
		t.Errorf("blank filters =\n%s", got)
	}
	// A result over maxLogOutput ends early, and before= continues it.
	if _, err := pool.Exec(ctx, `INSERT INTO logs (logged_at, service, level, msg, attrs)
		SELECT $1::timestamptz + i * interval '1 second', 'search-logs-test', 'INFO', 'bulk', jsonb_build_object('n', i, 'pad', repeat('x', 2000))
		FROM generate_series(1, 150) i`, start.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	seen := 0
	args := `{"search": "pad=xxx", "limit": 500}`
	for {
		page := search(args)
		if len(page) > maxLogOutput+300 { // the untrusted markers and the cursor
			t.Fatalf("page of %d bytes, want at most about %d", len(page), maxLogOutput)
		}
		seen += strings.Count(page, ": bulk ")
		_, next, more := strings.Cut(page, "more: call again with before=")
		if !more {
			break
		}
		args = `{"search": "pad=xxx", "limit": 500, "before": "` + strings.TrimSpace(next) + `"}`
	}
	if seen != 150 {
		t.Errorf("read %d bulk records over all pages, want 150", seen)
	}
	if got := search(`{"level": "loud"}`); !strings.HasPrefix(got, "invalid arguments: level") {
		t.Errorf("bad level = %q", got)
	}
	// Out of range is moved into range, not refused.
	if got, rest := unwrap(t, search(`{"limit": -1}`)); strings.Count(got, "\n") != 1 || !strings.HasPrefix(rest, "more: ") {
		t.Errorf("limit -1 =\n%s\nthen %s\nwant 1 record and the cursor", got, rest)
	}
	// The model must see what is wrong with its arguments.
	if got := search(`{"limit": "two"}`); !strings.HasPrefix(got, "invalid arguments: ") {
		t.Errorf("bad limit = %q", got)
	}
}
