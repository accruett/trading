package logger

import (
	"bytes"
	"log/slog"
	"strings"
	"testing"
	"time"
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
