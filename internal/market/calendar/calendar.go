// Package calendar knows NSE/BSE trading days and session times (IST),
// including holidays and special sessions such as Muhurat trading.
package calendar

import (
	"slices"
	"time"

	"github.com/accruett/trading/internal/config"
)

// Session is one trading day's timings as absolute instants.
type Session struct {
	Name      string // "" on a normal day, e.g. "Muhurat trading"
	PreOpenAt time.Time
	OpenAt    time.Time
	CloseAt   time.Time
}

// clock is a time of day in IST.
type clock struct{ hour, min int }

// hours are a session's timings as times of day.
type hours struct {
	preOpen clock
	open    clock
	close   clock
}

// special is a session on a day that is otherwise closed or has other hours.
type special struct {
	name  string
	hours hours
}

// normal are NSE equity and F&O hours on a regular trading day.
var normal = hours{preOpen: clock{9, 0}, open: clock{9, 15}, close: clock{15, 30}}

// maxClosedDays bounds NextSession's search; no real closure is this long.
const maxClosedDays = 14

// SessionOn returns the session on day's IST date, and false when there is
// none: a weekend, a holiday, or a year without holiday data (fail closed).
func SessionOn(day time.Time) (Session, bool) {
	d := day.In(config.IST)
	key := d.Format(time.DateOnly)

	if s, ok := specials[key]; ok { // a special session overrides weekends and holidays
		return sessionAt(d, s.name, s.hours), true
	}
	if !HasData(d) {
		return Session{}, false
	}
	if wd := d.Weekday(); wd == time.Saturday || wd == time.Sunday {
		return Session{}, false
	}
	if _, ok := holidays[key]; ok {
		return Session{}, false
	}
	return sessionAt(d, "", normal), true
}

// DayStart is 00:00 IST on t's IST date. It also takes a date column's value
// (midnight UTC), which falls on the same date in IST.
func DayStart(t time.Time) time.Time {
	y, m, d := t.In(config.IST).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, config.IST)
}

// HasData reports whether t's IST year has a holiday list. Without one every
// day of that year is closed, so callers can tell missing data from a closure.
func HasData(t time.Time) bool {
	return slices.Contains(years, t.In(config.IST).Year())
}

// NextSession returns the first session that has not closed by t: today's
// if it is still ahead or running, else the next trading day's. It returns
// false when there is none within maxClosedDays, which in practice means the
// next year's holiday list is missing (see HasData).
func NextSession(t time.Time) (Session, bool) {
	d := t.In(config.IST)
	for i := range maxClosedDays + 1 {
		// noon avoids any doubt about which date the instant falls on
		day := time.Date(d.Year(), d.Month(), d.Day()+i, 12, 0, 0, 0, config.IST)
		if s, ok := SessionOn(day); ok && t.Before(s.CloseAt) {
			return s, true
		}
	}
	return Session{}, false
}

// sessionAt builds the session with h's timings on d's date (d is in IST).
func sessionAt(d time.Time, name string, h hours) Session {
	return Session{
		Name:      name,
		PreOpenAt: at(d, h.preOpen),
		OpenAt:    at(d, h.open),
		CloseAt:   at(d, h.close),
	}
}

// at is clock c on d's date in IST.
func at(d time.Time, c clock) time.Time {
	y, m, day := d.Date()
	return time.Date(y, m, day, c.hour, c.min, 0, 0, config.IST)
}
