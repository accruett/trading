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

func TestHeartbeatRoundTrip(t *testing.T) {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	ctx := context.Background()

	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("NewPool: %v", err)
	}
	t.Cleanup(pool.Close) // cleanups run last-in-first-out: the DELETE below runs before this

	queries := db.New(pool)
	started := time.Now().UTC().Truncate(time.Microsecond) // postgres stores µs precision
	const svc, inst = "test-svc", "test-inst"
	t.Cleanup(func() {
		// hand-written pgx next to sqlc: same pool, no ceremony
		_, _ = pool.Exec(context.Background(),
			`DELETE FROM service_heartbeats WHERE service = $1`, svc)
	})

	if err := queries.UpsertHeartbeat(ctx, db.UpsertHeartbeatParams{
		Service: svc, Instance: inst, Version: "v-test", StartedAt: started,
	}); err != nil {
		t.Fatalf("UpsertHeartbeat: %v", err)
	}
	// second upsert must update, not duplicate
	if err := queries.UpsertHeartbeat(ctx, db.UpsertHeartbeatParams{
		Service: svc, Instance: inst, Version: "v-test-2", StartedAt: started,
	}); err != nil {
		t.Fatalf("UpsertHeartbeat (2nd): %v", err)
	}

	rows, err := queries.ListHeartbeats(ctx)
	if err != nil {
		t.Fatalf("ListHeartbeats: %v", err)
	}
	var found int
	for _, r := range rows {
		if r.Service != svc {
			continue
		}
		found++
		if r.Version != "v-test-2" {
			t.Errorf("Version = %q, want v-test-2", r.Version)
		}
		if !r.StartedAt.Equal(started) {
			t.Errorf("StartedAt = %v, want %v", r.StartedAt, started)
		}
	}
	if found != 1 {
		t.Fatalf("found %d rows for %s, want 1", found, svc)
	}
}
