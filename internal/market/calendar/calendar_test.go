package calendar

import (
	"slices"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
)

// ist is an instant on a date at hh:mm IST.
func ist(y int, m time.Month, d, hh, mm int) time.Time {
	return time.Date(y, m, d, hh, mm, 0, 0, config.IST)
}

func TestSessionOn(t *testing.T) {
	tests := []struct {
		name     string
		day      time.Time
		wantOpen time.Time // zero: no session
	}{
		{"normal day", ist(2026, 11, 4, 10, 0), ist(2026, 11, 4, 9, 15)},
		{"UTC input", time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC), ist(2026, 11, 4, 9, 15)}, // 01:30 IST on the 4th
		{"holiday", ist(2026, 11, 10, 10, 0), time.Time{}},
		{"saturday", ist(2026, 11, 7, 10, 0), time.Time{}},
		{"muhurat sunday", ist(2026, 11, 8, 10, 0), ist(2026, 11, 8, 14, 20)},
		{"budget sunday", ist(2026, 2, 1, 11, 0), ist(2026, 2, 1, 9, 15)},
		{"holiday in the first year", ist(2021, 1, 26, 10, 0), time.Time{}},
		{"holiday moved by a day", ist(2023, 6, 29, 10, 0), time.Time{}},
		{"the day it moved from", ist(2023, 6, 28, 10, 0), ist(2023, 6, 28, 9, 15)},
		{"saturday session", ist(2024, 1, 20, 10, 0), ist(2024, 1, 20, 9, 15)},
		{"normal day in the last year", ist(2027, 1, 4, 10, 0), ist(2027, 1, 4, 9, 15)},
		{"holiday in the last year", ist(2027, 4, 15, 10, 0), time.Time{}},
		{"year without data", ist(2030, 1, 7, 10, 0), time.Time{}}, // a Monday
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			s, ok := SessionOn(tt.day)
			if ok != !tt.wantOpen.IsZero() || !s.OpenAt.Equal(tt.wantOpen) {
				t.Errorf("SessionOn(%v) = %v, %v; want open at %v", tt.day, s.OpenAt, ok, tt.wantOpen)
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
		{"during session is today", ist(2026, 11, 4, 10, 0), ist(2026, 11, 4, 9, 15), ""},
		{"before pre-open is today", ist(2026, 11, 4, 7, 0), ist(2026, 11, 4, 9, 15), ""},
		{"friday evening skips to muhurat sunday", ist(2026, 11, 6, 16, 0), ist(2026, 11, 8, 14, 20), "Muhurat trading"},
		{"after muhurat is monday", ist(2026, 11, 8, 16, 0), ist(2026, 11, 9, 9, 15), ""},
		{"skips holiday", ist(2026, 11, 9, 16, 0), ist(2026, 11, 11, 9, 15), ""},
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
		if s, ok := NextSession(ist(2030, 1, 7, 10, 0)); ok {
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

// checkHours fails unless pre-open < open < close.
func checkHours(t *testing.T, what string, h hours) {
	t.Helper()
	if !before(h.preOpen, h.open) || !before(h.open, h.close) {
		t.Errorf("%s: want pre-open < open < close, got %+v", what, h)
	}
}

func TestHasData(t *testing.T) {
	if !HasData(ist(2026, 6, 1, 10, 0)) {
		t.Error("HasData(2026) = false, want true")
	}
	if HasData(ist(2030, 6, 1, 10, 0)) {
		t.Error("HasData(2030) = true, want false")
	}
	// 2020-12-31 20:00 UTC is already 2021-01-01 in IST, and 2020 has no list.
	if !HasData(time.Date(2020, 12, 31, 20, 0, 0, 0, time.UTC)) {
		t.Error("HasData uses the UTC year, want the IST year")
	}
}

func before(a, b clock) bool {
	return a.hour*60+a.min < b.hour*60+b.min
}

func TestDayStart(t *testing.T) {
	want := ist(2026, 11, 4, 0, 0)
	for name, in := range map[string]time.Time{
		"already the start":       want,
		"late evening":            ist(2026, 11, 4, 23, 59),
		"UTC, IST date differs":   time.Date(2026, 11, 3, 20, 0, 0, 0, time.UTC),
		"date column (UTC 00:00)": time.Date(2026, 11, 4, 0, 0, 0, 0, time.UTC),
	} {
		if got := DayStart(in); !got.Equal(want) {
			t.Errorf("%s: DayStart(%s) = %s, want %s", name, in, got, want)
		}
	}
}
