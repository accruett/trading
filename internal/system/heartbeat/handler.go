package heartbeat

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/system/buildinfo"
)

// handler is this feature's "controller": it holds what the actions need,
// and each method is one endpoint.
type handler struct {
	queries *db.Queries
}

// RegisterRoutes adds this feature's endpoints to the /api/v1 group.
func RegisterRoutes(api *gin.RouterGroup, queries *db.Queries) {
	h := &handler{queries: queries}
	api.GET("/system/status", h.status)
}

// serviceStatus is the API shape; DB rows are mapped to it, never sent as-is.
type serviceStatus struct {
	Service    string    `json:"service"`
	Instance   string    `json:"instance"`
	Version    string    `json:"version"`
	StartedAt  time.Time `json:"started_at"`
	LastSeenAt time.Time `json:"last_seen_at"`
	Alive      bool      `json:"alive"`
}

// status reports build info and liveness of every service.
// GET /api/v1/system/status
func (h *handler) status(c *gin.Context) {
	rows, err := h.queries.ListHeartbeats(c.Request.Context())
	if err != nil {
		_ = c.Error(err) // logged by the request logger, not sent to the client
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load service status"})
		return
	}

	services := make([]serviceStatus, 0, len(rows))
	for _, r := range rows {
		services = append(services, serviceStatus{
			Service:    r.Service,
			Instance:   r.Instance,
			Version:    r.Version,
			StartedAt:  r.StartedAt,
			LastSeenAt: r.LastSeenAt,
			Alive:      time.Since(r.LastSeenAt) < 3*Interval,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"version":  buildinfo.Version,
		"commit":   buildinfo.Commit,
		"services": services,
	})
}
