package ticker

import (
	"sync"
	"time"
)

// State is what the ticker is doing.
type State string

// Ticker states, as saved in ticker_status.state.
const (
	StateDisabled  State = "disabled"  // Run has not started yet
	StateIdle      State = "idle"      // waiting for the next session window
	StateStreaming State = "streaming" // stream running (Kite may be reconnecting inside it)
	StateRetrying  State = "retrying"  // stream returned an error, waiting to retry
)

// Status is the ticker's live state, safe for concurrent use. Run writes it;
// ScheduleStatus saves a snapshot, so the tick path never touches Postgres.
type Status struct {
	mu   sync.Mutex
	snap StatusSnapshot
}

// StatusSnapshot is a copy of a Status at one moment. Zero times and an empty
// LastError mean "not set".
type StatusSnapshot struct {
	State         State
	Tokens        int       // how many instruments the ticker subscribed to on its last connect
	NextConnectAt time.Time // when the next session window opens; set only while idle
	LastError     string    // the most recent stream error, kept after recovery
	LastErrorAt   time.Time
	LastTickAt    time.Time // when the last tick was received (local clock, not exchange time)
	SessionTicks  int64     // ticks since the stream last started
}

// NewStatus returns a Status in StateDisabled until Run starts.
func NewStatus() *Status {
	return &Status{snap: StatusSnapshot{State: StateDisabled}}
}

// Snapshot returns a copy of the current status.
func (s *Status) Snapshot() StatusSnapshot {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snap
}

// idle records that the ticker waits for the window opening at next.
func (s *Status) idle(next time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snap.State = StateIdle
	s.snap.NextConnectAt = next
}

// streaming records that a stream attempt for tokens instruments starts; the
// tick count restarts.
func (s *Status) streaming(tokens int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snap.State = StateStreaming
	s.snap.Tokens = tokens
	s.snap.NextConnectAt = time.Time{}
	s.snap.SessionTicks = 0
}

// noInstruments records that an attempt found nothing to subscribe to.
func (s *Status) noInstruments() {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snap.Tokens = 0
}

// retrying records err and that the ticker waits before the next attempt.
func (s *Status) retrying(err error, now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snap.State = StateRetrying
	s.snap.LastError = err.Error()
	s.snap.LastErrorAt = now
}

// tick records a tick received at now. It runs on the stream's read
// goroutine: a mutex and two assignments, no I/O.
func (s *Status) tick(now time.Time) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.snap.LastTickAt = now
	s.snap.SessionTicks++
}
