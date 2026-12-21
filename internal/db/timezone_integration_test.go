//go:build integration

package db_test

import (
	"context"
	"os"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
)

// TestTimesReadAsIST: a timestamptz is read in IST, both in Go and by SQL that
// takes its date, and stays the same moment.
func TestTimesReadAsIST(t *testing.T) {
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

	// 20:00 UTC on the 20th is 01:30 IST on the 21st.
	want := time.Date(2026, 12, 20, 20, 0, 0, 0, time.UTC)
	var got time.Time
	var day string
	if err := pool.QueryRow(ctx,
		`SELECT $1::timestamptz, ($1::timestamptz)::date::text`, want).Scan(&got, &day); err != nil {
		t.Fatalf("query: %v", err)
	}
	if !got.Equal(want) {
		t.Errorf("read %s, want the same moment as %s", got, want)
	}
	if s := got.Format(time.DateTime); s != "2026-12-21 01:30:00" {
		t.Errorf("Go reads %s, want 2026-12-21 01:30:00", s)
	}
	if day != "2026-12-21" {
		t.Errorf("SQL date is %s, want 2026-12-21", day)
	}
}
