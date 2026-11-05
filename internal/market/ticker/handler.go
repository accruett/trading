package ticker

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/db"
)

// handler serves marketd's ticker status to the UI, read from ticker_status.
type handler struct {
	queries *db.Queries
}

// RegisterRoutes adds the ticker status endpoint to the /api/v1 group.
func RegisterRoutes(api *gin.RouterGroup, queries *db.Queries) {
	h := &handler{queries: queries}
	api.GET("/market/ticker", h.status)
}

// statusResponse is the API shape; the DB row is mapped to it, never sent as-is.
type statusResponse struct {
	Source        string     `json:"source"`
	State         string     `json:"state"`
	Tokens        int32      `json:"tokens"`
	NextConnectAt *time.Time `json:"next_connect_at"`
	LastError     *string    `json:"last_error"`
	LastErrorAt   *time.Time `json:"last_error_at"`
	LastTickAt    *time.Time `json:"last_tick_at"`
	SessionTicks  int64      `json:"session_ticks"`
	UpdatedAt     time.Time  `json:"updated_at"`
	Alive         bool       `json:"alive"` // saved within 3×StatusInterval: marketd is running
}

// status returns what marketd's ticker is doing.
// GET /api/v1/market/ticker
func (h *handler) status(c *gin.Context) {
	row, err := h.queries.GetTickerStatus(c.Request.Context())
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusNotFound, gin.H{"error": "no ticker status yet, has marketd run?"})
		return
	}
	if err != nil {
		_ = c.Error(err) // logged by the request logger, not sent to the client
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load ticker status"})
		return
	}
	c.JSON(http.StatusOK, gin.H{"ticker": toResponse(row, time.Now())})
}

// toResponse maps a ticker_status row to the API shape as of now.
func toResponse(r db.TickerStatus, now time.Time) statusResponse {
	return statusResponse{
		Source:        r.Source,
		State:         r.State,
		Tokens:        r.Tokens,
		NextConnectAt: r.NextConnectAt,
		LastError:     r.LastError,
		LastErrorAt:   r.LastErrorAt,
		LastTickAt:    r.LastTickAt,
		SessionTicks:  r.SessionTicks,
		UpdatedAt:     r.UpdatedAt,
		Alive:         now.Sub(r.UpdatedAt) < 3*StatusInterval,
	}
}
