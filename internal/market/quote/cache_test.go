package quote_test

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/market/quote"
)

// handler serves the quote endpoints from the in-memory Cache.
type handler struct {
	quotes *quote.Cache
}

// RegisterRoutes adds the quote endpoints to the /api/v1 group.
func RegisterRoutes(api *gin.RouterGroup, quotes *quote.Cache) {
	h := &handler{quotes: quotes}
	api.GET("/market/quotes", h.list)
}

// quoteResponse is the API shape. ticker.Tick is the NATS wire format and is
// mapped here, so the API and the wire format can change independently.
type quoteResponse struct {
	Token    uint32    `json:"token"`
	LTPPaise int64     `json:"ltp_paise"`
	Volume   uint32    `json:"volume"`
	OI       uint32    `json:"oi"`
	At       time.Time `json:"at"` // exchange time of the tick; shows how fresh it is
}

// list returns the latest quote of every instrument trader has received.
// GET /api/v1/market/quotes
func (h *handler) list(c *gin.Context) {
	ticks := h.quotes.All()
	quotes := make([]quoteResponse, 0, len(ticks)) // [] not null when empty
	for _, t := range ticks {
		quotes = append(quotes, quoteResponse{
			Token:    t.Token,
			LTPPaise: t.LTPPaise,
			Volume:   t.Volume,
			OI:       t.OI,
			At:       t.At,
		})
	}
	c.JSON(http.StatusOK, gin.H{"quotes": quotes})
}
