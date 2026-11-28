package logs

import (
	"encoding/json"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/db"
)

const (
	defaultLimit = 200
	maxLimit     = 1000
)

// atLeast maps a minimum level (the level query parameter) onto the stored
// slog level names it shows. debug shows every record, so it is no filter.
var atLeast = map[string][]string{
	"debug": nil,
	"info":  {"INFO", "WARN", "ERROR"},
	"warn":  {"WARN", "ERROR"},
	"error": {"ERROR"},
}

// handler serves the stored log records.
type handler struct {
	queries *db.Queries
}

// RegisterRoutes adds the logs endpoint to the /api/v1 group.
func RegisterRoutes(api *gin.RouterGroup, queries *db.Queries) {
	h := &handler{queries: queries}
	api.GET("/system/logs", h.list)
}

// logResponse is the API shape of one record; attrs is the record's other
// keys as a JSON object.
type logResponse struct {
	Time    time.Time       `json:"time"`
	Service string          `json:"service"`
	Level   string          `json:"level"`
	Msg     string          `json:"msg"`
	Attrs   json.RawMessage `json:"attrs"`
}

// list returns the newest records matching the filters, newest first.
// GET /api/v1/system/logs?service=&level=&q=&before=&limit=
//
//	service  exact name (natsd, marketd, trader); empty: every service
//	level    minimum: debug (default), info, warn, error
//	q        text in msg or attrs (as key=value), ignoring case
//	before   RFC 3339 time: only records logged before it
//	limit    1..1000, default 200
func (h *handler) list(c *gin.Context) {
	params, msg := parseFilters(c)
	if msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	rows, err := h.queries.ListLogs(c.Request.Context(), params)
	if err != nil {
		_ = c.Error(err) // logged by the request logger, not sent to the client
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load logs"})
		return
	}

	out := make([]logResponse, 0, len(rows)) // [] not null when empty
	for _, r := range rows {
		out = append(out, logResponse{
			Time:    r.LoggedAt,
			Service: r.Service,
			Level:   r.Level,
			Msg:     r.Msg,
			Attrs:   r.Attrs,
		})
	}
	c.JSON(http.StatusOK, gin.H{"logs": out})
}

// parseFilters reads the query parameters; msg says what is wrong with them.
func parseFilters(c *gin.Context) (params db.ListLogsParams, msg string) {
	params.RowLimit = defaultLimit
	if s := c.Query("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxLimit {
			return params, "limit must be a number from 1 to 1000"
		}
		params.RowLimit = int32(n) //nolint:gosec // checked above: 1..1000
	}

	level := strings.ToLower(c.Query("level"))
	if level == "" {
		level = "debug" // like the other filters, empty means no filter
	}
	levels, ok := atLeast[level]
	if !ok {
		return params, "level must be debug, info, warn or error"
	}
	params.Levels = levels

	if s := c.Query("before"); s != "" {
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return params, "before must be an RFC 3339 time, e.g. 2026-11-28T10:15:00+05:30"
		}
		params.Before = &t
	}
	if s := c.Query("service"); s != "" {
		params.Service = &s
	}
	if s := strings.TrimSpace(c.Query("q")); s != "" {
		params.Search = &s
	}
	return params, ""
}
