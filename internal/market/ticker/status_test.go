package ticker

import (
	"errors"
	"testing"
	"time"
)

func TestStatusTransitions(t *testing.T) {
	st := NewStatus("kite", 7)
	if got := st.Snapshot(); got.State != StateDisabled || got.Source != "kite" || got.Tokens != 7 {
		t.Fatalf("new status = %+v, want disabled kite with 7 tokens", got)
	}

	next := time.Date(2026, 11, 6, 3, 25, 0, 0, time.UTC)
	st.idle(next)
	if got := st.Snapshot(); got.State != StateIdle || !got.NextConnectAt.Equal(next) {
		t.Errorf("after idle = %+v, want idle until %v", got, next)
	}

	st.streaming()
	at := time.Date(2026, 11, 6, 3, 46, 0, 0, time.UTC)
	st.tick(at)
	st.tick(at)
	got := st.Snapshot()
	if got.State != StateStreaming || !got.NextConnectAt.IsZero() || got.SessionTicks != 2 || !got.LastTickAt.Equal(at) {
		t.Errorf("after 2 ticks = %+v, want streaming, no next connect, 2 ticks at %v", got, at)
	}

	st.retrying(errors.New("session expired"), at)
	got = st.Snapshot()
	if got.State != StateRetrying || got.LastError != "session expired" || !got.LastErrorAt.Equal(at) {
		t.Errorf("after retrying = %+v, want retrying with the error at %v", got, at)
	}

	st.streaming() // a new attempt restarts the count, keeps the last error and tick
	got = st.Snapshot()
	if got.SessionTicks != 0 || got.LastError != "session expired" || !got.LastTickAt.Equal(at) {
		t.Errorf("after restart = %+v, want 0 ticks, last error and tick kept", got)
	}
}
