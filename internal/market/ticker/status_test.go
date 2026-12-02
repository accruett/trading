package ticker

import (
	"errors"
	"testing"
	"time"
)

func TestStatusTransitions(t *testing.T) {
	st := NewStatus()
	if got := st.Snapshot(); got.State != StateDisabled || got.Tokens != 0 {
		t.Fatalf("new status = %+v, want disabled with 0 tokens", got)
	}

	next := time.Date(2026, 11, 6, 3, 25, 0, 0, time.UTC)
	st.idle(next)
	if got := st.Snapshot(); got.State != StateIdle || !got.NextConnectAt.Equal(next) {
		t.Errorf("after idle = %+v, want idle until %v", got, next)
	}

	st.streaming(7)
	at := time.Date(2026, 11, 6, 3, 46, 0, 0, time.UTC)
	st.tick(at)
	st.tick(at)
	got := st.Snapshot()
	if got.State != StateStreaming || got.Tokens != 7 || !got.NextConnectAt.IsZero() || got.SessionTicks != 2 || !got.LastTickAt.Equal(at) {
		t.Errorf("after 2 ticks = %+v, want streaming 7 tokens, no next connect, 2 ticks at %v", got, at)
	}

	st.retrying(errors.New("session expired"), at)
	got = st.Snapshot()
	if got.State != StateRetrying || got.LastError != "session expired" || !got.LastErrorAt.Equal(at) {
		t.Errorf("after retrying = %+v, want retrying with the error at %v", got, at)
	}

	st.streaming(5) // a new attempt restarts the count, keeps the last error and tick
	got = st.Snapshot()
	if got.Tokens != 5 || got.SessionTicks != 0 || got.LastError != "session expired" || !got.LastTickAt.Equal(at) {
		t.Errorf("after restart = %+v, want 0 ticks, last error and tick kept", got)
	}
}
