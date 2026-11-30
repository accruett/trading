package candle

import (
	"io"
	"log/slog"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/market/calendar"
)

func TestSetSession(t *testing.T) {
	day := func(d, h int) time.Time { return time.Date(2026, 11, d, h, 0, 0, 0, config.IST) }
	thursday, _ := calendar.SessionOn(day(26, 12))
	friday, _ := calendar.SessionOn(day(27, 12))

	tests := []struct {
		name string
		now  time.Time
		want calendar.Session
	}{
		{"next trading day replaces the previous session", day(27, 8), friday},
		{"weekend keeps the previous session", day(29, 8), thursday},
		{"holiday keeps the previous session", day(24, 8), thursday},
	}
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b := NewBuilder(nil)
			b.SetSession(thursday)

			setSession(b, tt.now, log)

			if b.session != tt.want {
				t.Errorf("session = %+v, want %+v", b.session, tt.want)
			}
		})
	}
}

// A builder left on yesterday's session drops today's ticks until the job
// moves it to today.
func TestSetSessionBuildsTheNextDay(t *testing.T) {
	thursday, _ := calendar.SessionOn(time.Date(2026, 11, 26, 12, 0, 0, 0, config.IST))
	b := NewBuilder(nil)
	b.SetSession(thursday)
	tk := tick(10000, time.Date(2026, 11, 27, 9, 20, 0, 0, config.IST))

	b.BuildFromTick(tk)
	if n := len(b.candles[TF1m]); n != 0 {
		t.Fatalf("before the job: %d 1m candles, want 0", n)
	}

	setSession(b, time.Date(2026, 11, 27, 8, 0, 0, 0, config.IST), slog.New(slog.NewTextHandler(io.Discard, nil)))
	b.BuildFromTick(tk)
	if n := len(b.candles[TF1m]); n != 1 {
		t.Fatalf("after the job: %d 1m candles, want 1", n)
	}
}
