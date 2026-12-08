package tools

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/system/heartbeat"
)

// SystemStatus returns the get_system_status tool.
func SystemStatus(queries *db.Queries) Tool {
	return Tool{
		Name: "get_system_status",
		Description: "Whether marketd, engine and trader are running, their version and when each started. " +
			"A recent start means a restart (deploy, reboot, by hand or crash): search_logs may show why. " +
			"natsd is not listed: it reports no heartbeat. Times are IST.",
		InputSchema: &jsonschema.Schema{Type: "object"}, // no arguments
		Run: func(ctx context.Context, _ int64, _ json.RawMessage) (string, error) {
			rows, err := queries.ListHeartbeats(ctx)
			if err != nil {
				return "", fmt.Errorf("list heartbeats: %w", err)
			}
			return formatSystemStatus(rows, time.Now()), nil
		},
	}
}

// formatSystemStatus writes one line per expected service for the model, from
// its newest heartbeat: a renamed server leaves its old rows behind.
func formatSystemStatus(rows []db.ServiceHeartbeat, now time.Time) string {
	var b strings.Builder
	fmt.Fprintf(&b, "now: %s\n", ist(now))
	for _, service := range []string{"marketd", "engine", "trader"} {
		var r db.ServiceHeartbeat
		for _, row := range rows {
			if row.Service == service && row.LastSeenAt.After(r.LastSeenAt) {
				r = row
			}
		}
		if r.Service == "" {
			fmt.Fprintf(&b, "%s: DOWN, never started\n", service)
			continue
		}
		state := "running"
		if now.Sub(r.LastSeenAt) >= 3*heartbeat.Interval {
			state = "DOWN"
		}
		fmt.Fprintf(&b, "%s on %s: %s, version %s, started %s, last seen %s\n",
			r.Service, r.Instance, state, r.Version, ist(r.StartedAt), ist(r.LastSeenAt))
	}
	return b.String()
}
