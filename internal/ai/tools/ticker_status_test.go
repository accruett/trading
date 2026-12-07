package tools

import (
	"strings"
	"testing"
	"time"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/ticker"
)

func TestFormatTickerStatus(t *testing.T) {
	saved := time.Date(2026, 12, 7, 4, 30, 0, 0, time.UTC) // 10:00 IST
	lastTick := saved.Add(-time.Second)
	next := time.Date(2026, 12, 8, 3, 25, 0, 0, time.UTC)

	lastError := "session expired"

	// The error is left over from before the stream recovered: not shown.
	streaming := formatTickerStatus(db.TickerStatus{
		State: "streaming", LastTickAt: &lastTick, LastError: &lastError, LastErrorAt: &lastTick, UpdatedAt: saved,
	}, saved)
	want := "now: Mon 2026-12-07 10:00:00 IST\n" +
		"marketd running: true (status saved Mon 2026-12-07 10:00:00 IST)\n" +
		"state: streaming\n" +
		"last tick: Mon 2026-12-07 09:59:59 IST\n"
	if streaming != want {
		t.Errorf("streaming =\n%s\nwant\n%s", streaming, want)
	}

	// marketd stopped: the row keeps its last state, so only the age tells.
	stopped := formatTickerStatus(db.TickerStatus{
		State: "idle", NextConnectAt: &next, UpdatedAt: saved,
	}, saved.Add(3*ticker.StatusInterval))
	for _, part := range []string{
		"marketd running: false (status saved Mon 2026-12-07 10:00:00 IST)\n",
		"state: idle\n",
		"next connect: Tue 2026-12-08 08:55:00 IST\n",
	} {
		if !strings.Contains(stopped, part) {
			t.Errorf("stopped has no %q:\n%s", part, stopped)
		}
	}

	retrying := formatTickerStatus(db.TickerStatus{
		State: "retrying", LastError: &lastError, LastErrorAt: &lastTick, UpdatedAt: saved,
	}, saved)
	if part := "last error: session expired at Mon 2026-12-07 09:59:59 IST\n"; !strings.Contains(retrying, part) {
		t.Errorf("retrying has no %q:\n%s", part, retrying)
	}
}
