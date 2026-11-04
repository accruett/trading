// Package calendar knows NSE/BSE trading days and session times (IST):
// weekends, exchange holidays and special sessions such as Muhurat trading.
// Both binaries import it; the holiday data in holidays.go is typed in from
// NSE circulars.
package calendar

import (
	"slices"
	"time"

	"github.com/accruett/trading/internal/config"
)

// Phase is where the market is in its trading day.
type Phase string

// Phases of a trading day. Pre-open is call-auction order entry; in
// PreOpenMatch the exchange matches those orders and no orders can be placed
// or changed until the open. The market is Closed outside a session and on
// days without one.
const (
	Closed       Phase = "closed"
	PreOpen      Phase = "pre_open"
	PreOpenMatch Phase = "pre_open_match"
	Open         Phase = "open"
)

// Session is one trading day's timings as absolute instants.
type Session struct {
	Name           string // "" on a normal day, e.g. "Muhurat trading"
	PreOpenAt      time.Time
	PreOpenMatchAt time.Time // pre-open order entry ends, matching starts
	OpenAt         time.Time
	CloseAt        time.Time
}

// clock is a time of day in IST.
type clock struct{ hour, min int }

// hours are a session's timings as times of day.
type hours struct {
	preOpen      clock
	preOpenMatch clock
	open         clock
	close        clock
}

// special is a session on a day that is otherwise closed or has other hours.
type special struct {
	name  string
	hours hours
}

// normal are NSE equity and F&O hours on a regular trading day.
var normal = hours{preOpen: clock{9, 0}, preOpenMatch: clock{9, 8}, open: clock{9, 15}, close: clock{15, 30}}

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

// PhaseAt returns the market phase at t. Intervals are half-open: at the
// exact close time the market is Closed.
func PhaseAt(t time.Time) Phase {
	s, ok := SessionOn(t)
	switch {
	case !ok, t.Before(s.PreOpenAt), !t.Before(s.CloseAt):
		return Closed
	case t.Before(s.PreOpenMatchAt):
		return PreOpen
	case t.Before(s.OpenAt):
		return PreOpenMatch
	default:
		return Open
	}
}

// IsOpen reports whether the market is in its normal session at t.
func IsOpen(t time.Time) bool {
	return PhaseAt(t) == Open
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
		Name:           name,
		PreOpenAt:      at(d, h.preOpen),
		PreOpenMatchAt: at(d, h.preOpenMatch),
		OpenAt:         at(d, h.open),
		CloseAt:        at(d, h.close),
	}
}

// at is clock c on d's date in IST.
func at(d time.Time, c clock) time.Time {
	y, m, day := d.Date()
	return time.Date(y, m, day, c.hour, c.min, 0, 0, config.IST)
}
