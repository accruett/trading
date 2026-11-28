package quote

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
)

// handler serves the quote endpoints from the in-memory Cache.
type handler struct {
	quotes *Cache
}

// RegisterRoutes adds the quote endpoints to the /api/v1 group.
func RegisterRoutes(api *gin.RouterGroup, quotes *Cache) {
	h := &handler{quotes: quotes}
	api.GET("/market/quotes", h.list)
}

// quoteResponse is the API shape. ticker.Tick is the NATS wire format and is
// mapped here, so the API and the wire format can change independently.
type quoteResponse struct {
	InstrumentID int64     `json:"instrument_id"`
	LTPPaise     int64     `json:"ltp_paise"`
	Volume       int64     `json:"volume"`
	OI           int64     `json:"oi"`
	At           time.Time `json:"at"` // exchange time of the tick; shows how fresh it is
}

// list returns the latest quote of every instrument trader has received.
// GET /api/v1/market/quotes
func (h *handler) list(c *gin.Context) {
	ticks := h.quotes.All()
	quotes := make([]quoteResponse, 0, len(ticks)) // [] not null when empty
	for _, t := range ticks {
		quotes = append(quotes, quoteResponse{
			InstrumentID: t.InstrumentID,
			LTPPaise:     t.LTPPaise,
			Volume:       t.Volume,
			OI:           t.OI,
			At:           t.At,
		})
	}
	c.JSON(http.StatusOK, gin.H{"quotes": quotes})
}
