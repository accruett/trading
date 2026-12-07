package tools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

func TestCall(t *testing.T) {
	var logged bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, nil))

	ok := Tool{Name: "echo", Run: func(ctx context.Context, userID int64, args json.RawMessage) (string, error) {
		if _, limited := ctx.Deadline(); !limited {
			t.Error("Run got a ctx without a deadline")
		}
		if userID != 7 {
			t.Errorf("userID = %d, want 7", userID)
		}
		return string(args), nil
	}}
	out, err := ok.Call(t.Context(), log, 7, json.RawMessage(`{"a":1}`))
	if err != nil || out != `{"a":1}` {
		t.Errorf("Call = %q, %v", out, err)
	}
	if !strings.Contains(logged.String(), "tool=echo user_id=7") {
		t.Errorf("call not logged: %s", logged.String())
	}

	logged.Reset()
	errDB := errors.New("db down")
	bad := Tool{Name: "bad", Run: func(context.Context, int64, json.RawMessage) (string, error) {
		return "partial", errDB
	}}
	if out, err := bad.Call(t.Context(), log, 7, nil); out != "" || !errors.Is(err, errDB) {
		t.Errorf("Call = %q, %v, want empty and db down", out, err)
	}
	if !strings.Contains(logged.String(), "db down") {
		t.Errorf("failure not logged: %s", logged.String())
	}
}

// Without the recover in Call, a panicking tool kills the whole trader.
func TestCallRecoversPanic(t *testing.T) {
	var logged bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logged, nil))
	tool := Tool{Name: "boom", Run: func(context.Context, int64, json.RawMessage) (string, error) {
		panic("out of range")
	}}

	if out, err := tool.Call(t.Context(), log, 7, nil); out != "" || err == nil {
		t.Errorf("Call = %q, %v, want empty and an error", out, err)
	}
	if !strings.Contains(logged.String(), "out of range") {
		t.Errorf("panic not logged: %s", logged.String())
	}
}
