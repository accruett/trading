package jobs

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/nats-io/nats.go"
)

// requestTimeout bounds each NATS request; a binary that is down shows as
// unreachable.
const requestTimeout = 2 * time.Second

// handler serves the jobs endpoints by asking each binary over NATS.
type handler struct {
	nc *nats.Conn
}

// RegisterRoutes adds this feature's endpoints to the /api/v1 group.
func RegisterRoutes(api *gin.RouterGroup, nc *nats.Conn) {
	h := &handler{nc: nc}
	api.GET("/system/jobs", h.list)
	api.POST("/system/jobs/:service/:name/run", h.run)
}

// serviceJobs is one binary's jobs in the API.
type serviceJobs struct {
	Service   string    `json:"service"`
	Reachable bool      `json:"reachable"`
	Jobs      []jobInfo `json:"jobs"`
}

// list returns every service's jobs.
// GET /api/v1/system/jobs
func (h *handler) list(c *gin.Context) {
	out := make([]serviceJobs, 0, len(Services))
	for _, svc := range Services {
		sj := serviceJobs{Service: svc, Jobs: []jobInfo{}}
		var r listReply
		if err := h.request(c, fmt.Sprintf(subjectList, svc), nil, &r); err != nil {
			_ = c.Error(err) // logged by the request logger, not sent to the client
		} else {
			sj.Reachable = true
			if r.Jobs != nil {
				sj.Jobs = r.Jobs
			}
		}
		out = append(out, sj)
	}
	c.JSON(http.StatusOK, gin.H{"services": out})
}

// run starts a job now; it does not wait for the job to finish. A job that
// is already running is not started again (409).
// POST /api/v1/system/jobs/:service/:name/run
func (h *handler) run(c *gin.Context) {
	svc, name := c.Param("service"), c.Param("name")
	if !slices.Contains(Services, svc) {
		c.JSON(http.StatusNotFound, gin.H{"error": "unknown service"})
		return
	}
	var r runReply
	if err := h.request(c, fmt.Sprintf(subjectRun, svc), runRequest{Name: name}, &r); err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusBadGateway, gin.H{"error": svc + " is not reachable"})
		return
	}
	switch {
	case r.NotFound:
		c.JSON(http.StatusNotFound, gin.H{"error": "unknown job"})
	case r.Running:
		c.JSON(http.StatusConflict, gin.H{"error": "job is already running"})
	case r.Error != "":
		_ = c.Error(errors.New(r.Error))
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to start job"})
	default:
		c.JSON(http.StatusAccepted, gin.H{"service": svc, "job": name})
	}
}

// request sends req as JSON on subject and decodes the answer into reply.
func (h *handler) request(c *gin.Context, subject string, req, reply any) error {
	data, err := json.Marshal(req)
	if err != nil {
		return fmt.Errorf("encode %s: %w", subject, err)
	}
	ctx, cancel := context.WithTimeout(c.Request.Context(), requestTimeout)
	defer cancel()
	msg, err := h.nc.RequestWithContext(ctx, subject, data)
	if err != nil {
		return fmt.Errorf("request %s: %w", subject, err)
	}
	if err := json.Unmarshal(msg.Data, reply); err != nil {
		return fmt.Errorf("decode %s: %w", subject, err)
	}
	return nil
}
