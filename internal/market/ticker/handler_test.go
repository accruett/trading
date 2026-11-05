package ticker

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/accruett/trading/internal/db"
)

func TestToResponse(t *testing.T) {
	updated := time.Date(2026, 11, 5, 3, 46, 0, 0, time.UTC)
	row := db.TickerStatus{
		Instance: "host", Source: "kite", State: "idle", Tokens: 7,
		NextConnectAt: &updated, SessionTicks: 0, UpdatedAt: updated,
	}

	got, err := json.Marshal(toResponse(row, updated.Add(StatusInterval)))
	if err != nil {
		t.Fatal(err)
	}
	want := `{"source":"kite","state":"idle","tokens":7,"next_connect_at":"2026-11-05T03:46:00Z",` +
		`"last_error":null,"last_error_at":null,"last_tick_at":null,"session_ticks":0,` +
		`"updated_at":"2026-11-05T03:46:00Z","alive":true}`
	if string(got) != want {
		t.Errorf("json =\n%s\nwant\n%s", got, want)
	}

	if toResponse(row, updated.Add(3*StatusInterval)).Alive {
		t.Error("alive after 3×StatusInterval, want false")
	}
}
