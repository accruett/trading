package quote

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/ticker"
)

// handler serves the quote endpoints from the in-memory Cache.
type handler struct {
	quotes  *Cache
	queries *db.Queries
}

// RegisterRoutes adds the quote endpoints to the /api/v1 group.
func RegisterRoutes(api *gin.RouterGroup, quotes *Cache, queries *db.Queries) {
	h := &handler{quotes: quotes, queries: queries}
	api.GET("/market/quotes", h.list)
}

// quoteResponse is the API shape. ticker.Tick is the NATS wire format and is
// mapped here, so the API and the wire format can change independently.
type quoteResponse struct {
	InstrumentID  int64     `json:"instrument_id"`
	Tradingsymbol string    `json:"tradingsymbol"` // empty when there is no instruments row
	Segment       string    `json:"segment"`
	LTPPaise      int64     `json:"ltp_paise"`
	Volume        int64     `json:"volume"`
	OI            int64     `json:"oi"`
	At            time.Time `json:"at"` // exchange time of the tick; shows how fresh it is
}

// list returns the latest quote of every instrument trader has received,
// with its symbol from the instruments table.
// GET /api/v1/market/quotes
func (h *handler) list(c *gin.Context) {
	ticks := h.quotes.All()
	if len(ticks) == 0 {
		c.JSON(http.StatusOK, gin.H{"quotes": []quoteResponse{}})
		return
	}
	ids := make([]int64, len(ticks))
	for i, t := range ticks {
		ids[i] = t.InstrumentID
	}
	rows, err := h.queries.InstrumentSymbols(c.Request.Context(), ids)
	if err != nil {
		_ = c.Error(err) // logged by the request logger, not sent to the client
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load instruments"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"quotes": toResponses(ticks, rows)})
}

// toResponses maps ticks to the API shape, adding each one's symbol and
// segment from rows. A tick with no row keeps them empty.
func toResponses(ticks []ticker.Tick, rows []db.InstrumentSymbolsRow) []quoteResponse {
	byID := make(map[int64]db.InstrumentSymbolsRow, len(rows))
	for _, r := range rows {
		byID[r.ID] = r
	}
	out := make([]quoteResponse, 0, len(ticks)) // [] not null when empty
	for _, t := range ticks {
		r := byID[t.InstrumentID]
		out = append(out, quoteResponse{
			InstrumentID:  t.InstrumentID,
			Tradingsymbol: r.Tradingsymbol,
			Segment:       r.Segment,
			LTPPaise:      t.LTPPaise,
			Volume:        t.Volume,
			OI:            t.OI,
			At:            t.At,
		})
	}
	return out
}
