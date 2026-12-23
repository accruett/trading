// Package universe serves the API for the universe: the cash and index
// instruments the app works with, chosen by an admin. marketd streams ticks
// and syncs candle history for them (it reads universe_instruments itself),
// and strategies will choose only from them.
package universe

import (
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/candle"
)

// minQueryLen is the shortest search text; shorter ones match too much.
const minQueryLen = 2

// earliestHistory is the first day candles can be synced from: market/calendar
// has no holiday lists before it, so a backtest could not use older ones.
var earliestHistory = time.Date(2021, time.January, 1, 0, 0, 0, 0, config.IST)

// handler holds what the universe endpoints need; each method is one
// endpoint.
type handler struct {
	queries *db.Queries
	broker  string // instruments must be listed by this broker, the one marketd streams from
}

// RegisterRoutes adds the universe endpoints to a group that is behind
// auth.RequireUser. The universe is app-wide: any logged-in user may change
// it, as there are no roles yet.
func RegisterRoutes(authed *gin.RouterGroup, queries *db.Queries, broker string) {
	h := &handler{queries: queries, broker: broker}
	authed.GET("/market/universe", h.list)
	authed.PUT("/market/universe/:instrument_id", h.add)
	authed.DELETE("/market/universe/:instrument_id", h.remove)
	authed.PUT("/market/universe/:instrument_id/history", h.setHistoryFrom)
	authed.GET("/market/instruments/search", h.search)
}

// instrumentResponse is the API shape of a universe instrument.
type instrumentResponse struct {
	InstrumentID   int64      `json:"instrument_id"`
	Segment        string     `json:"segment"`
	Tradingsymbol  string     `json:"tradingsymbol"`
	Name           string     `json:"name"`
	InstrumentType string     `json:"instrument_type"`
	AddedAt        time.Time  `json:"added_at"`
	HistoryFrom    *string    `json:"history_from"`    // YYYY-MM-DD, the day its candles go back to; null: the default look-back
	FirstCandleAt  *time.Time `json:"first_candle_at"` // oldest stored 1m candle; null without any
	Listed         bool       `json:"listed"`          // false: the broker no longer lists this row, so marketd skips it
}

// searchResponse is the API shape of a search result.
type searchResponse struct {
	InstrumentID   int64  `json:"instrument_id"`
	Segment        string `json:"segment"`
	Tradingsymbol  string `json:"tradingsymbol"`
	Name           string `json:"name"`
	InstrumentType string `json:"instrument_type"`
	InUniverse     bool   `json:"in_universe"`
}

// list returns the universe.
// GET /api/v1/market/universe
func (h *handler) list(c *gin.Context) {
	rows, err := h.queries.ListUniverse(c.Request.Context(), h.broker)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list the universe"})
		return
	}
	ids := make([]int64, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	// 1m, as backtests need it; it can start later than HistoryFrom, for a stock
	// listed since.
	candles, err := h.queries.ListFirstCandles(c.Request.Context(), db.ListFirstCandlesParams{InstrumentIds: ids, Timeframe: candle.TF1m.String()})
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list the universe"})
		return
	}
	first := make(map[int64]*time.Time, len(candles))
	for _, row := range candles {
		first[row.InstrumentID] = &row.StartAt
	}

	out := make([]instrumentResponse, 0, len(rows))
	for _, r := range rows {
		var historyFrom *string
		if r.HistoryFrom != nil {
			day := r.HistoryFrom.Format(time.DateOnly)
			historyFrom = &day
		}
		out = append(out, instrumentResponse{
			InstrumentID:   r.ID,
			Segment:        r.Segment,
			Tradingsymbol:  r.Tradingsymbol,
			Name:           r.Name,
			InstrumentType: r.InstrumentType,
			AddedAt:        r.AddedAt,
			HistoryFrom:    historyFrom,
			FirstCandleAt:  first[r.ID],
			Listed:         r.Listed,
		})
	}
	c.JSON(http.StatusOK, gin.H{"instruments": out})
}

// add puts a cash or index instrument the broker lists into the universe.
// Adding one that is already in is not an error.
// PUT /api/v1/market/universe/:instrument_id
func (h *handler) add(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	n, err := h.queries.AddToUniverse(c.Request.Context(), db.AddToUniverseParams{Broker: h.broker, InstrumentID: id})
	switch {
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to add the instrument"})
	case n == 0:
		c.JSON(http.StatusNotFound, gin.H{"error": "no cash or index instrument with this id is listed by the broker"})
	default:
		c.Status(http.StatusNoContent)
	}
}

// historyRequest is the body of PUT /market/universe/:instrument_id/history.
type historyRequest struct {
	From string `json:"from"` // YYYY-MM-DD
}

// setHistoryFrom saves the day an instrument's candles should go back to; the
// next history sync fetches from it.
// PUT /api/v1/market/universe/:instrument_id/history
func (h *handler) setHistoryFrom(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	var req historyRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	from, err := time.ParseInLocation(time.DateOnly, req.From, config.IST)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "from must be a date like 2021-01-01"})
		return
	}
	if from.Before(earliestHistory) || !from.Before(calendar.DayStart(time.Now())) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "from must be between 1 Jan 2021 and yesterday"})
		return
	}
	n, err := h.queries.SetHistoryFrom(c.Request.Context(), db.SetHistoryFromParams{HistoryFrom: from, InstrumentID: id})
	switch {
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save the start day"})
	case n == 0:
		c.JSON(http.StatusNotFound, gin.H{"error": "instrument not in the universe"})
	default:
		c.Status(http.StatusNoContent)
	}
}

// remove takes an instrument out of the universe.
// DELETE /api/v1/market/universe/:instrument_id
func (h *handler) remove(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	n, err := h.queries.RemoveFromUniverse(c.Request.Context(), id)
	switch {
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to remove the instrument"})
	case n == 0:
		c.JSON(http.StatusNotFound, gin.H{"error": "instrument not in the universe"})
	default:
		c.Status(http.StatusNoContent)
	}
}

// search finds cash and index instruments the broker lists by symbol prefix
// or name, at most 50, and says which are in the universe already.
// GET /api/v1/market/instruments/search?q=
func (h *handler) search(c *gin.Context) {
	q := strings.TrimSpace(c.Query("q"))
	if utf8.RuneCountInString(q) < minQueryLen {
		c.JSON(http.StatusBadRequest, gin.H{"error": "q must be at least 2 characters"})
		return
	}
	rows, err := h.queries.SearchInstruments(c.Request.Context(), db.SearchInstrumentsParams{
		Broker: h.broker, Pattern: escapeLike(q), Exact: q,
	})
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to search instruments"})
		return
	}
	out := make([]searchResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, searchResponse{
			InstrumentID:   r.ID,
			Segment:        r.Segment,
			Tradingsymbol:  r.Tradingsymbol,
			Name:           r.Name,
			InstrumentType: r.InstrumentType,
			InUniverse:     r.InUniverse,
		})
	}
	c.JSON(http.StatusOK, gin.H{"instruments": out})
}

// idParam parses the :instrument_id path parameter, answering 400 when it is
// not a positive integer.
func idParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("instrument_id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "instrument_id must be a positive integer"})
		return 0, false
	}
	return id, true
}

// likeEscaper escapes the ILIKE wildcards, so search text matches literally.
var likeEscaper = strings.NewReplacer(`\`, `\\`, `%`, `\%`, `_`, `\_`)

// escapeLike returns s with its ILIKE wildcards escaped.
func escapeLike(s string) string {
	return likeEscaper.Replace(s)
}
