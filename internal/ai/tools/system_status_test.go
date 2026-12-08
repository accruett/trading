package tools

import (
	"testing"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/system/heartbeat"
)

func TestFormatSystemStatus(t *testing.T) {
	now := time.Date(2026, 12, 8, 4, 30, 0, 0, time.UTC) // 10:00 IST
	started := now.Add(-time.Hour)

	got := formatSystemStatus([]db.ServiceHeartbeat{
		{Service: "engine", Instance: "srv", Version: "abc", StartedAt: started, LastSeenAt: now.Add(-3 * heartbeat.Interval)},
		{Service: "marketd", Instance: "old-name", Version: "aaa", StartedAt: started, LastSeenAt: now.Add(-24 * time.Hour)},
		{Service: "marketd", Instance: "srv", Version: "abc", StartedAt: started, LastSeenAt: now.Add(-heartbeat.Interval)},
	}, now)
	want := "now: Tue 2026-12-08 10:00:00 IST\n" +
		"marketd on srv: running, version abc, started Tue 2026-12-08 09:00:00 IST, last seen Tue 2026-12-08 09:59:45 IST\n" +
		"engine on srv: DOWN, version abc, started Tue 2026-12-08 09:00:00 IST, last seen Tue 2026-12-08 09:59:15 IST\n" +
		"trader: DOWN, never started\n"
	if got != want {
		t.Errorf("got\n%s\nwant\n%s", got, want)
	}
}
