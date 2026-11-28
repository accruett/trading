package ticker

import (
	"encoding/json"
	"testing"
	"time"
)

func TestSubscribeDecodesTicksAndDropsBadMessages(t *testing.T) {
	nc := testConn(t)

	got := make(chan Tick, 2)
	if _, err := Subscribe(nc, SubjectAll, func(tk Tick) { got <- tk }, discard); err != nil {
		t.Fatalf("Subscribe: %v", err)
	}
	// Flush waits for the server to confirm, so the subscription is
	// registered before anything is published.
	if err := nc.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	want := Tick{
		InstrumentID: 7,
		LTPPaise:     187450,
		Volume:       50600,
		At:           time.Date(2026, 11, 5, 3, 45, 0, 400_000_000, time.UTC),
	}
	data, err := json.Marshal(want)
	if err != nil {
		t.Fatalf("Marshal: %v", err)
	}

	// The bad message goes first. One subscription gets messages in publish
	// order, so by the time the good tick arrives the bad one has already
	// been handled (and must have been dropped).
	if err := nc.Publish(subject(1), []byte("not json")); err != nil {
		t.Fatalf("Publish bad: %v", err)
	}
	if err := nc.Publish(subject(want.InstrumentID), data); err != nil {
		t.Fatalf("Publish tick: %v", err)
	}

	select {
	case tk := <-got:
		if !tk.At.Equal(want.At) {
			t.Errorf("At = %v, want %v", tk.At, want.At)
		}
		tk.At = want.At // compared above; time.Time is compared with Equal
		if tk != want {
			t.Errorf("tick = %+v, want %+v", tk, want)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("no tick received")
	}

	select {
	case tk := <-got:
		t.Errorf("unexpected extra tick %+v (bad message not dropped?)", tk)
	default:
	}
}
