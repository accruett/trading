//go:build integration

package logs_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/logger"
	"github.com/accruett/trading/internal/messaging"
	"github.com/accruett/trading/internal/system/logs"
)

func TestStartStoresRecords(t *testing.T) {
	dbURL := os.Getenv("DB_URL")
	if dbURL == "" {
		t.Skip("DB_URL not set")
	}
	quiet := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, cancel := context.WithTimeout(context.Background(), 8*time.Second)
	defer cancel()

	pool, err := db.Connect(ctx, config.DB{URL: dbURL, MaxConns: 2}, "integration-test")
	if err != nil {
		t.Fatalf("Connect: %v", err)
	}
	t.Cleanup(pool.Close)
	// A service name of its own, so the test only sees (and removes) its rows.
	service := fmt.Sprintf("logtest-%d", time.Now().UnixNano())
	t.Cleanup(func() {
		_, _ = pool.Exec(context.Background(), `DELETE FROM logs WHERE service = $1`, service)
	})

	srv, err := messaging.StartServer(config.Natsd{Host: "127.0.0.1", Port: -1, StoreDir: t.TempDir()}, quiet)
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	t.Cleanup(func() { messaging.StopServer(srv) })
	nc, err := messaging.ConnectInProcess("test", srv, quiet)
	if err != nil {
		t.Fatalf("ConnectInProcess: %v", err)
	}
	t.Cleanup(func() { messaging.Close(nc) })
	js, err := jetstream.New(nc)
	if err != nil {
		t.Fatalf("jetstream.New: %v", err)
	}
	if err := logger.CreateOrUpdateStream(ctx, js); err != nil {
		t.Fatalf("CreateOrUpdateStream: %v", err)
	}

	subject := "system.v1.log." + service
	publish := func(data string) {
		t.Helper()
		if _, err := js.Publish(ctx, subject, []byte(data)); err != nil {
			t.Fatalf("Publish: %v", err)
		}
	}
	record := func(msg string) string {
		return fmt.Sprintf(`{"time":"2026-11-28T09:15:00+05:30","level":"INFO","msg":%q,"service":%q,"component":"test"}`, msg, service)
	}

	publish(record("first"))
	publish(`not a log record`) // terminated, does not block the others
	publish(record("second"))

	stop := logs.Start(ctx, js, db.New(pool), quiet)
	defer stop()
	waitForRows(ctx, t, pool, service, 2)

	// Idle longer than a fetch waits: an empty fetch must not pause the store
	// (a pause would be 10 s, past this test's deadline for the next row).
	time.Sleep(3 * time.Second)
	publish(record("third"))
	waitForRows(ctx, t, pool, service, 3)

	var level, msg, attrs string
	var at time.Time
	if err := pool.QueryRow(ctx, `SELECT logged_at, level, msg, attrs::text FROM logs
		WHERE service = $1 AND msg = 'first'`, service).Scan(&at, &level, &msg, &attrs); err != nil {
		t.Fatalf("select: %v", err)
	}
	if want := time.Date(2026, 11, 28, 3, 45, 0, 0, time.UTC); !at.Equal(want) || level != "INFO" || attrs != `{"component": "test"}` {
		t.Errorf("row = %v %s %s %s, want %v INFO {\"component\": \"test\"}", at, level, msg, attrs, want)
	}
}

// waitForRows waits until the logs table has want rows for service.
func waitForRows(ctx context.Context, t *testing.T, pool *pgxpool.Pool, service string, want int) {
	t.Helper()
	for {
		var n int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM logs WHERE service = $1`, service).Scan(&n); err != nil {
			t.Fatalf("count (want %d rows): %v", want, err)
		}
		if n == want {
			return
		}
		select {
		case <-ctx.Done():
			t.Fatalf("logs has %d rows for %s, want %d", n, service, want)
		case <-time.After(50 * time.Millisecond):
		}
	}
}
