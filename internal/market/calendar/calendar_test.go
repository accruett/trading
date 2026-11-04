package calendar

import (
	"slices"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
)

// ist is an instant on a date at hh:mm:ss IST.
func ist(y int, m time.Month, d, hh, mm, ss int) time.Time {
	return time.Date(y, m, d, hh, mm, ss, 0, config.IST)
}

func TestPhaseAt(t *testing.T) {
	tests := []struct {
		name string
		at   time.Time
		want Phase
	}{
		{"before pre-open", ist(2026, 11, 4, 8, 59, 59), Closed},
		{"pre-open starts", ist(2026, 11, 4, 9, 0, 0), PreOpen},
		{"last order entry second", ist(2026, 11, 4, 9, 7, 59), PreOpen},
		{"pre-open matching", ist(2026, 11, 4, 9, 8, 0), PreOpenMatch},
		{"buffer before open", ist(2026, 11, 4, 9, 14, 59), PreOpenMatch},
		{"market opens", ist(2026, 11, 4, 9, 15, 0), Open},
		{"last second", ist(2026, 11, 4, 15, 29, 59), Open},
		{"close is closed", ist(2026, 11, 4, 15, 30, 0), Closed},
		{"UTC input", time.Date(2026, 11, 4, 3, 45, 0, 0, time.UTC), Open}, // 09:15 IST
		{"holiday", ist(2026, 11, 10, 10, 0, 0), Closed},
		{"saturday", ist(2026, 11, 7, 10, 0, 0), Closed},
		{"muhurat pre-open", ist(2026, 11, 8, 14, 10, 0), PreOpen},
		{"muhurat matching", ist(2026, 11, 8, 14, 13, 0), PreOpenMatch},
		{"muhurat open", ist(2026, 11, 8, 14, 30, 0), Open},
		{"muhurat day morning", ist(2026, 11, 8, 10, 0, 0), Closed},
		{"budget sunday", ist(2026, 2, 1, 11, 0, 0), Open},
		{"year without data", ist(2030, 1, 7, 10, 0, 0), Closed}, // a Monday
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if got := PhaseAt(tt.at); got != tt.want {
				t.Errorf("PhaseAt(%v) = %q, want %q", tt.at, got, tt.want)
			}
		})
	}
}

func TestNextSession(t *testing.T) {
	tests := []struct {
		name     string
		at       time.Time
		wantOpen time.Time
		wantName string
	}{
		{"during session is today", ist(2026, 11, 4, 10, 0, 0), ist(2026, 11, 4, 9, 15, 0), ""},
		{"before pre-open is today", ist(2026, 11, 4, 7, 0, 0), ist(2026, 11, 4, 9, 15, 0), ""},
		{"friday evening skips to muhurat sunday", ist(2026, 11, 6, 16, 0, 0), ist(2026, 11, 8, 14, 20, 0), "Muhurat trading"},
		{"after muhurat is monday", ist(2026, 11, 8, 16, 0, 0), ist(2026, 11, 9, 9, 15, 0), ""},
		{"skips holiday", ist(2026, 11, 9, 16, 0, 0), ist(2026, 11, 11, 9, 15, 0), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ok := NextSession(tt.at)
			if !ok {
				t.Fatalf("NextSession(%v): no session", tt.at)
			}
			if !s.OpenAt.Equal(tt.wantOpen) || s.Name != tt.wantName {
				t.Errorf("NextSession(%v) = %q opens %v, want %q opens %v",
					tt.at, s.Name, s.OpenAt, tt.wantName, tt.wantOpen)
			}
		})
	}

	t.Run("none without data", func(t *testing.T) {
		if s, ok := NextSession(ist(2030, 1, 7, 10, 0, 0)); ok {
			t.Errorf("NextSession in 2030 = %+v, want none", s)
		}
	})
}

// TestDataIsValid catches typos in holidays.go.
func TestDataIsValid(t *testing.T) {
	for key, name := range holidays {
		d, err := time.Parse(time.DateOnly, key)
		if err != nil {
			t.Errorf("holiday %q (%s): %v", key, name, err)
			continue
		}
		if !slices.Contains(years, d.Year()) {
			t.Errorf("holiday %s (%s): year %d is not in years", key, name, d.Year())
		}
		if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
			t.Errorf("holiday %s (%s) is on a %s; only weekdays are listed", key, name, wd)
		}
	}
	for key, s := range specials {
		if _, err := time.Parse(time.DateOnly, key); err != nil {
			t.Errorf("special %q (%s): %v", key, s.name, err)
		}
		checkHours(t, "special "+key+" ("+s.name+")", s.hours)
	}
	checkHours(t, "normal", normal)
}

// checkHours fails unless pre-open < pre-open match < open < close.
func checkHours(t *testing.T, what string, h hours) {
	t.Helper()
	if !before(h.preOpen, h.preOpenMatch) || !before(h.preOpenMatch, h.open) || !before(h.open, h.close) {
		t.Errorf("%s: want pre-open < pre-open match < open < close, got %+v", what, h)
	}
}

func TestHasData(t *testing.T) {
	if !HasData(ist(2026, 6, 1, 10, 0, 0)) {
		t.Error("HasData(2026) = false, want true")
	}
	if HasData(ist(2030, 6, 1, 10, 0, 0)) {
		t.Error("HasData(2030) = true, want false")
	}
	// 2025-12-31 20:00 UTC is already 2026-01-01 in IST.
	if !HasData(time.Date(2025, 12, 31, 20, 0, 0, 0, time.UTC)) {
		t.Error("HasData uses the UTC year, want the IST year")
	}
}

func before(a, b clock) bool {
	return a.hour*60+a.min < b.hour*60+b.min
}
