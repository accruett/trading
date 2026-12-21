package candle

import (
	"net/http"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
)

const (
	defaultLimit = 200
	maxLimit     = 1000
)

// handler serves the stored candles.
type handler struct {
	queries *db.Queries
	now     func() time.Time
}

// RegisterRoutes adds the candles endpoint to the /api/v1 group.
func RegisterRoutes(api *gin.RouterGroup, queries *db.Queries) {
	h := &handler{queries: queries, now: time.Now}
	api.GET("/market/candles", h.list)
}

// candleResponse is the API shape of one stored candle. Forming is true
// while its bucket in today's session has not ended: marketd still updates
// the row every second.
type candleResponse struct {
	StartAt    time.Time `json:"start_at"`
	OpenPaise  int64     `json:"open_paise"`
	HighPaise  int64     `json:"high_paise"`
	LowPaise   int64     `json:"low_paise"`
	ClosePaise int64     `json:"close_paise"`
	Volume     int64     `json:"volume"`
	Forming    bool      `json:"forming"`
}

// list returns one instrument's stored candles of one timeframe, newest first.
// GET /api/v1/market/candles?instrument_id=&timeframe=&before=&limit=
//
//	instrument_id  required, instruments.id
//	timeframe      required: 1m, 5m, 15m, 1h, 1d
//	before         RFC 3339 time: only candles that start before it
//	limit          1..1000, default 200
func (h *handler) list(c *gin.Context) {
	params, tf, msg := parseParams(c)
	if msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	rows, err := h.queries.ListCandles(c.Request.Context(), params)
	if err != nil {
		_ = c.Error(err) // logged by the request logger, not sent to the client
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load candles"})
		return
	}

	now := h.now()
	out := make([]candleResponse, 0, len(rows)) // [] not null when empty
	for _, r := range rows {
		out = append(out, candleResponse{
			StartAt:    r.StartAt,
			OpenPaise:  r.OpenPaise,
			HighPaise:  r.HighPaise,
			LowPaise:   r.LowPaise,
			ClosePaise: r.ClosePaise,
			Volume:     r.Volume,
			Forming:    Forming(r.StartAt, tf, now),
		})
	}
	c.JSON(http.StatusOK, gin.H{"candles": out})
}

// parseParams reads the query parameters; msg says what is wrong with them.
func parseParams(c *gin.Context) (params db.ListCandlesParams, tf TimeFrame, msg string) {
	id, err := strconv.ParseInt(c.Query("instrument_id"), 10, 64)
	if err != nil || id < 1 {
		return params, tf, "instrument_id must be a positive number"
	}
	params.InstrumentID = id

	if err := tf.UnmarshalText([]byte(c.Query("timeframe"))); err != nil {
		return params, tf, "timeframe must be 1m, 5m, 15m, 1h or 1d"
	}
	params.Timeframe = tf.String()

	params.RowLimit = defaultLimit
	if s := c.Query("limit"); s != "" {
		n, err := strconv.Atoi(s)
		if err != nil || n < 1 || n > maxLimit {
			return params, tf, "limit must be a number from 1 to 1000"
		}
		params.RowLimit = int32(n) //nolint:gosec // checked above: 1..1000
	}

	if s := c.Query("before"); s != "" {
		t, err := time.Parse(time.RFC3339Nano, s)
		if err != nil {
			return params, tf, "before must be an RFC 3339 time, e.g. 2026-11-28T10:15:00+05:30"
		}
		params.Before = &t
	}
	return params, tf, ""
}

// Forming reports whether the candle of timeframe tf starting at start is
// still being built at now: it belongs to today's session and its bucket has
// not ended. A candle marketd stopped updating (marketd down) still counts.
func Forming(start time.Time, tf TimeFrame, now time.Time) bool {
	s, ok := calendar.SessionOn(now)
	if !ok || start.Before(calendar.DayStart(s.OpenAt)) {
		return false
	}
	return now.Before(bucketEnd(s, start, tf))
}
