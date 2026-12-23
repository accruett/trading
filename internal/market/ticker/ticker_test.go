package ticker

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"slices"
	"testing"
	"time"

	"github.com/nats-io/nats.go"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/instrument"
	"github.com/accruett/trading/internal/messaging"
)

var discard = slog.New(slog.NewTextHandler(io.Discard, nil))

func TestStreamSessionRetriesUntilCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()

	nc := testConn(t)
	sub, err := nc.SubscribeSync(SubjectAll)
	if err != nil {
		t.Fatalf("SubscribeSync: %v", err)
	}
	if err := nc.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	// Instrument 42 is the broker's token "7"; instrument 43 has no token.
	tm := testTokenMap(db.ListBrokerInstrumentsRow{BrokerToken: "7", InstrumentID: 42})

	calls := 0
	stream := func(_ context.Context, tokens []string, onTick func(string, Tick)) error {
		calls++
		if len(tokens) != 1 || tokens[0] != "7" {
			t.Errorf("tokens = %v, want [7]", tokens)
		}
		onTick("7", Tick{})
		onTick("8", Tick{}) // not subscribed, not mapped: dropped
		if calls == 3 {
			cancel() // the 3rd attempt runs until shutdown
			return nil
		}
		return errors.New("connection lost")
	}

	st := NewStatus()
	var got []Tick // what onTick received; read after done, so no race
	done := make(chan struct{})
	go func() {
		defer close(done)
		streamSession(ctx, stream, fixedIDs(42, 43), tm, nc, st, time.Millisecond, func(t Tick) { got = append(got, t) }, discard)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("streamSession did not return after ctx was cancelled")
	}
	if calls != 3 {
		t.Errorf("stream called %d times, want 3", calls)
	}

	// onTick got every mapped tick, one per attempt, with its platform id.
	if len(got) != 3 {
		t.Fatalf("onTick got %d ticks, want 3", len(got))
	}
	for i, tk := range got {
		if tk.InstrumentID != 42 {
			t.Errorf("onTick tick %d instrument_id = %d, want 42", i+1, tk.InstrumentID)
		}
	}

	// Cancelled during the 3rd attempt: still streaming, one tick since it
	// started, and the 2nd attempt's error kept.
	snap := st.Snapshot()
	if snap.State != StateStreaming || snap.Tokens != 1 || snap.SessionTicks != 1 || snap.LastError != "connection lost" ||
		snap.LastErrorAt.IsZero() || snap.LastTickAt.IsZero() {
		t.Errorf("status = %+v, want streaming, 1 tick, last error \"connection lost\"", snap)
	}

	// Every mapped tick, one per attempt, reached NATS under its platform id.
	for i := 1; i <= 3; i++ {
		msg, err := sub.NextMsg(time.Second)
		if err != nil {
			t.Fatalf("tick %d: %v", i, err)
		}
		if msg.Subject != subject(42) {
			t.Errorf("tick %d subject = %q, want %q", i, msg.Subject, subject(42))
		}
		var got Tick
		if err := json.Unmarshal(msg.Data, &got); err != nil || got.InstrumentID != 42 {
			t.Errorf("tick %d = %s (err %v), want instrument_id 42", i, msg.Data, err)
		}
	}
	if msg, err := sub.NextMsg(50 * time.Millisecond); err == nil {
		t.Errorf("unmapped tick published on %q", msg.Subject)
	}
}

func TestStreamSessionStopsDuringRetryDelay(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	stream := func(context.Context, []string, func(string, Tick)) error {
		time.AfterFunc(10*time.Millisecond, cancel) // cancelled while streamSession waits an hour
		return errors.New("connection lost")
	}

	nc := testConn(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		streamSession(ctx, stream, fixedIDs(1), testTokenMap(db.ListBrokerInstrumentsRow{BrokerToken: "1", InstrumentID: 1}), nc, NewStatus(), time.Hour, func(Tick) {}, discard)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("streamSession waited out retryDelay after ctx was cancelled")
	}
}

func TestStreamSessionStopsAtDeadline(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Millisecond)
	defer cancel()
	stream := func(ctx context.Context, _ []string, _ func(string, Tick)) error {
		<-ctx.Done() // a healthy stream runs until the session window ends
		return nil
	}

	nc := testConn(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		streamSession(ctx, stream, fixedIDs(1), testTokenMap(db.ListBrokerInstrumentsRow{BrokerToken: "1", InstrumentID: 1}), nc, NewStatus(), time.Hour, func(Tick) {}, discard)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("streamSession did not return at the window's end")
	}
}

// TestStreamSessionReloadsIDs: each attempt subscribes to what ids returns
// then; with nothing to subscribe to, or a failed load, it does not connect
// and the status says why.
func TestStreamSessionReloadsIDs(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	tm := testTokenMap(
		db.ListBrokerInstrumentsRow{BrokerToken: "7", InstrumentID: 42},
		db.ListBrokerInstrumentsRow{BrokerToken: "8", InstrumentID: 43},
	)

	// What ids returns on each call: one instrument, a failed load, none, two.
	lists := [][]int64{{42}, nil, nil, {42, 43}}
	loads := 0
	st := NewStatus()
	var statuses []StatusSnapshot // status at each load, after the previous attempt
	ids := func(context.Context) ([]int64, error) {
		statuses = append(statuses, st.Snapshot())
		loads++
		if loads == 2 {
			return nil, errors.New("db down")
		}
		return lists[loads-1], nil
	}
	var subscribed [][]string
	stream := func(_ context.Context, tokens []string, _ func(string, Tick)) error {
		subscribed = append(subscribed, tokens)
		if len(subscribed) == 2 {
			cancel()
			return nil
		}
		return errors.New("connection lost")
	}

	done := make(chan struct{})
	go func() {
		defer close(done)
		streamSession(ctx, stream, ids, tm, testConn(t), st, time.Millisecond, func(Tick) {}, discard)
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("streamSession did not return after ctx was cancelled")
	}

	if loads != 4 || len(subscribed) != 2 {
		t.Fatalf("loads = %d, stream calls = %d, want 4 and 2", loads, len(subscribed))
	}
	if !slices.Equal(subscribed[0], []string{"7"}) || !slices.Equal(subscribed[1], []string{"7", "8"}) {
		t.Errorf("subscribed = %v, want [[7] [7 8]]", subscribed)
	}
	// Before the 3rd and 4th loads: the failed load's error (last count kept),
	// then the empty list's (count reset).
	if s := statuses[2]; s.State != StateRetrying || s.Tokens != 1 || s.LastError != "load instruments: db down" {
		t.Errorf("after a failed load: %+v, want retrying, 1 token, the load error", s)
	}
	if s := statuses[3]; s.State != StateRetrying || s.Tokens != 0 || s.LastError != errNoInstruments.Error() {
		t.Errorf("after an empty list: %+v, want retrying, 0 tokens, %q", s, errNoInstruments)
	}
	if s := st.Snapshot(); s.State != StateStreaming || s.Tokens != 2 {
		t.Errorf("final status = %+v, want streaming 2 tokens", s)
	}
}

// fixedIDs returns an IDs that always returns ids.
func fixedIDs(ids ...int64) IDs {
	return func(context.Context) ([]int64, error) { return ids, nil }
}

func TestWindow(t *testing.T) {
	ist := func(day string, hour, minute int) time.Time {
		d, err := time.ParseInLocation(time.DateOnly, day, config.IST)
		if err != nil {
			t.Fatal(err)
		}
		return d.Add(time.Duration(hour)*time.Hour + time.Duration(minute)*time.Minute)
	}

	tests := []struct {
		name       string
		now        time.Time
		start, end time.Time
	}{
		{"before pre-open", ist("2026-11-05", 7, 0), ist("2026-11-05", 8, 55), ist("2026-11-05", 15, 45)},
		{"mid-session", ist("2026-11-05", 11, 0), ist("2026-11-05", 8, 55), ist("2026-11-05", 15, 45)},
		{"after close: next day", ist("2026-11-05", 15, 30), ist("2026-11-06", 8, 55), ist("2026-11-06", 15, 45)},
		{"friday evening: monday", ist("2026-11-13", 18, 0), ist("2026-11-16", 8, 55), ist("2026-11-16", 15, 45)},
		{"holiday skipped", ist("2026-11-09", 18, 0), ist("2026-11-11", 8, 55), ist("2026-11-11", 15, 45)},
		{"muhurat on a sunday", ist("2026-11-06", 18, 0), ist("2026-11-08", 14, 0), ist("2026-11-08", 15, 45)},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			start, end, ok := window(tt.now)
			if !ok {
				t.Fatal("window: no session")
			}
			if !start.Equal(tt.start) || !end.Equal(tt.end) {
				t.Errorf("window = [%v, %v], want [%v, %v]", start, end, tt.start, tt.end)
			}
		})
	}

	t.Run("no holiday data", func(t *testing.T) {
		if _, _, ok := window(ist("2030-06-03", 10, 0)); ok {
			t.Error("window: got a session in a year without holiday data")
		}
	})
}

// testTokenMap returns a TokenMap holding rows, without Postgres.
func testTokenMap(rows ...db.ListBrokerInstrumentsRow) *instrument.TokenMap {
	tm := instrument.NewTokenMap(nil, "test")
	tm.Set(rows)
	return tm
}

// testConn starts an in-process NATS server and returns a client connected
// to it; both are closed when the test ends.
func testConn(t *testing.T) *nats.Conn {
	t.Helper()
	srv, err := messaging.StartServer(config.Natsd{Host: "127.0.0.1", Port: -1, StoreDir: t.TempDir()}, discard)
	if err != nil {
		t.Fatalf("StartServer: %v", err)
	}
	nc, err := messaging.ConnectInProcess("test", srv, discard)
	if err != nil {
		messaging.StopServer(srv)
		t.Fatalf("ConnectInProcess: %v", err)
	}
	t.Cleanup(func() {
		messaging.Close(nc) // client first, then the server it talks to
		messaging.StopServer(srv)
	})
	return nc
}

func TestSubject(t *testing.T) {
	if got, want := subject(1042), "market.v1.tick.1042"; got != want {
		t.Errorf("Subject = %q, want %q", got, want)
	}
}

func TestPublisher(t *testing.T) {
	nc := testConn(t)
	sub, err := nc.SubscribeSync(SubjectAll)
	if err != nil {
		t.Fatalf("SubscribeSync: %v", err)
	}
	// Make sure the server has registered the subscription before publishing.
	if err := nc.Flush(); err != nil {
		t.Fatalf("Flush: %v", err)
	}

	want := Tick{
		InstrumentID: 1042,
		LTPPaise:     187450,
		Volume:       50600,
		OI:           12,
		At:           time.Date(2026, 11, 5, 3, 45, 0, 400_000_000, time.UTC),
	}
	publisher(nc, discard)(want)

	msg, err := sub.NextMsg(2 * time.Second)
	if err != nil {
		t.Fatalf("NextMsg: %v", err)
	}
	if msg.Subject != subject(want.InstrumentID) {
		t.Errorf("subject = %q, want %q", msg.Subject, subject(want.InstrumentID))
	}
	var got Tick
	if err := json.Unmarshal(msg.Data, &got); err != nil {
		t.Fatalf("unmarshal %s: %v", msg.Data, err)
	}
	// time.Time: compare with Equal, not ==, as the decoded location pointer differs.
	if got.InstrumentID != want.InstrumentID || got.LTPPaise != want.LTPPaise || got.Volume != want.Volume ||
		got.OI != want.OI || !got.At.Equal(want.At) {
		t.Errorf("tick = %+v, want %+v", got, want)
	}
}
