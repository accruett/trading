package logger

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/accruett/trading/internal/config"
)

func TestTimeInIST(t *testing.T) {
	var buf bytes.Buffer
	h := slog.NewJSONHandler(&buf, &slog.HandlerOptions{ReplaceAttr: timeInIST})
	r := slog.NewRecord(time.Date(2026, 11, 21, 3, 45, 0, 0, time.UTC), slog.LevelInfo, "x", 0)
	if err := h.Handle(t.Context(), r); err != nil {
		t.Fatal(err)
	}
	if want := `"time":"2026-11-21T09:15:00+05:30"`; !strings.Contains(buf.String(), want) {
		t.Errorf("got %s, want it to contain %s", buf.String(), want)
	}
}

// writes keeps each Write call separately: logs.Publisher publishes one
// Write as one NATS message, so a record must arrive in exactly one call.
type writes [][]byte

func (w *writes) Write(p []byte) (int, error) {
	*w = append(*w, bytes.Clone(p))
	return len(p), nil
}

func TestNewSendsJSONWhateverTheFormat(t *testing.T) {
	prev := slog.Default()
	t.Cleanup(func() { slog.SetDefault(prev) })

	var jsonOut writes
	log, err := New(config.Log{Level: "info", Format: "text"}, "trader", "v1.2.3", &jsonOut)
	if err != nil {
		t.Fatalf("New: %v", err)
	}
	log.Debug("below level")
	log.Info("hello", "component", "quotes")

	if len(jsonOut) != 1 {
		t.Fatalf("jsonOut got %d writes, want 1 (one record, debug filtered out): %q", len(jsonOut), jsonOut)
	}
	var rec map[string]any
	if err := json.Unmarshal(jsonOut[0], &rec); err != nil {
		t.Fatalf("jsonOut got non-JSON %q: %v", jsonOut[0], err)
	}
	if rec["msg"] != "hello" || rec["service"] != "trader" || rec["version"] != "v1.2.3" || rec["component"] != "quotes" {
		t.Errorf("record = %s, want msg, service, version and component", jsonOut[0])
	}
}
