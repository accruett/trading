package ticker

import (
	"testing"
	"time"
)

func TestStatusParams(t *testing.T) {
	ist := time.FixedZone("IST", 5*3600+1800)
	at := time.Date(2026, 11, 5, 9, 16, 0, 0, ist)

	p := statusParams("host", StatusSnapshot{
		Source: "kite", State: StateStreaming, Tokens: 7,
		LastTickAt: at, SessionTicks: 42,
	})
	if p.Instance != "host" || p.Source != "kite" || p.State != "streaming" || p.Tokens != 7 || p.SessionTicks != 42 {
		t.Errorf("params = %+v", p)
	}
	if p.NextConnectAt != nil || p.LastError != nil || p.LastErrorAt != nil {
		t.Errorf("unset fields = %v, %v, %v, want all nil", p.NextConnectAt, p.LastError, p.LastErrorAt)
	}
	if p.LastTickAt == nil || !p.LastTickAt.Equal(at) || p.LastTickAt.Location() != time.UTC {
		t.Errorf("LastTickAt = %v, want %v in UTC", p.LastTickAt, at)
	}

	p = statusParams("host", StatusSnapshot{State: StateRetrying, LastError: "boom", LastErrorAt: at})
	if p.LastError == nil || *p.LastError != "boom" || p.LastErrorAt == nil {
		t.Errorf("error fields = %v, %v, want boom at %v", p.LastError, p.LastErrorAt, at)
	}
}
