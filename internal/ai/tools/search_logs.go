package tools

import (
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/google/jsonschema-go/jsonschema"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/system/logs"
)

const (
	defaultLogLimit = 100
	maxLogLimit     = 500
	maxLogLine      = 1000    // bytes; a panic's stack trace is much longer
	fullLineLimit   = 5       // up to this limit, lines are not cut
	maxLogOutput    = 100_000 // bytes; clients refuse or cut very long results
)

// searchLogsArgs is what the model sends to search_logs.
type searchLogsArgs struct {
	Service string     `json:"service"`
	Level   string     `json:"level"`
	Search  string     `json:"search"`
	Limit   int32      `json:"limit"`
	Since   *time.Time `json:"since"`
	Before  *time.Time `json:"before"`
}

// SearchLogs returns the search_logs tool.
func SearchLogs(queries *db.Queries) Tool {
	return Tool{
		Name: "search_logs",
		Description: "Log records of natsd, marketd, engine and trader, newest first, kept for 7 days. " +
			"Use it to find out why something failed. Times are IST.",
		InputSchema: &jsonschema.Schema{
			Type: "object",
			Properties: map[string]*jsonschema.Schema{
				"service": {Type: "string", Description: "natsd, marketd, engine or trader; default all"},
				"level":   {Type: "string", Description: "minimum level: debug, info, warn or error; default debug"},
				"search":  {Type: "string", Description: "text in the message or in its details written as key=value, ignoring case"},
				"limit":   {Type: "integer", Description: "how many records, 1 to 500, default 100"},
				"since":   {Type: "string", Description: "RFC 3339 time, e.g. 2026-12-08T09:15:00+05:30: only records logged at or after it"},
				"before":  {Type: "string", Description: "RFC 3339 time: only records logged before it, to read the next page"},
			},
		},
		Run: func(ctx context.Context, _ int64, raw json.RawMessage) (string, error) {
			args := searchLogsArgs{Limit: defaultLogLimit}
			if len(raw) > 0 {
				if err := json.Unmarshal(raw, &args); err != nil {
					// Not a tool failure: the model reads this and corrects its call.
					return "invalid arguments: " + err.Error(), nil
				}
			}

			level := cmp.Or(strings.ToLower(args.Level), "debug")
			levels, ok := logs.AtLeast[level]
			if !ok {
				return "invalid arguments: level must be debug, info, warn or error", nil
			}

			limit := min(max(args.Limit, 1), maxLogLimit)
			rows, err := queries.ListLogs(ctx, db.ListLogsParams{
				Service:  filter(args.Service),
				Levels:   levels,
				Search:   filter(args.Search),
				Since:    args.Since,
				Before:   args.Before,
				RowLimit: limit,
			})
			if err != nil {
				return "", fmt.Errorf("list logs: %w", err)
			}
			if len(rows) == 0 {
				return "No matching log records.", nil
			}

			var b strings.Builder
			var oldest time.Time // of the records written
			more := len(rows) == int(limit)
			for _, r := range rows {
				line := redact(fmt.Sprintf("%s %s %s: %s %s", ist(r.LoggedAt), r.Level, r.Service, r.Msg, r.Attrs))
				if limit > fullLineLimit && len(line) > maxLogLine {
					// ToValidUTF8 drops a character cut in half.
					line = strings.ToValidUTF8(line[:maxLogLine], "") +
						fmt.Sprintf("... (cut: use limit %d or less for full lines)", fullLineLimit)
				}
				if b.Len() > 0 && b.Len()+len(line) > maxLogOutput {
					more = true // the rest goes on the next page
					break
				}
				b.WriteString(line)
				b.WriteString("\n")
				oldest = r.LoggedAt
			}
			out := untrusted("log records", b.String())

			if more {
				out += fmt.Sprintf("more: call again with before=%s\n", oldest.In(config.IST).Format(time.RFC3339Nano))
			}
			return out, nil
		},
	}
}

// filter turns an argument into a ListLogs filter. Models also send "" for an
// argument they don't use: blank means no filter.
func filter(s string) *string {
	s = strings.TrimSpace(s)
	if s == "" {
		return nil
	}
	return &s
}
