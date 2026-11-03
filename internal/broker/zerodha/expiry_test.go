package zerodha

import (
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
)

func TestExpiresAt(t *testing.T) {
	ist := func(d, h, m int) time.Time { return time.Date(2026, 11, d, h, m, 0, 0, config.IST) }
	tests := []struct {
		name string
		now  time.Time
		want time.Time
	}{
		{"before reset same day", ist(3, 5, 59), ist(3, 6, 0)},
		{"exactly at reset rolls to next day", ist(3, 6, 0), ist(4, 6, 0)},
		{"just after reset", ist(3, 6, 1), ist(4, 6, 0)},
		{"market hours", ist(3, 10, 30), ist(4, 6, 0)},
		{"late night", ist(3, 23, 59), ist(4, 6, 0)},
		{"after midnight IST", ist(4, 0, 30), ist(4, 6, 0)},
		{"month end", time.Date(2026, 11, 30, 20, 0, 0, 0, config.IST), time.Date(2026, 12, 1, 6, 0, 0, 0, config.IST)},
		// 2026-11-03 20:30 UTC is 2026-11-04 02:00 IST: the IST date must win
		{"UTC input, IST date differs", time.Date(2026, 11, 3, 20, 30, 0, 0, time.UTC), ist(4, 6, 0)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got := expiresAt(tt.now)
			if !got.Equal(tt.want) {
				t.Errorf("expiresAt(%s) = %s, want %s", tt.now, got, tt.want)
			}
			if got.Location() != time.UTC {
				t.Errorf("expiresAt location = %s, want UTC", got.Location())
			}
		})
	}
}
