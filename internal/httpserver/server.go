// Package httpserver builds the Gin router marketd, engine and trader use (middleware,
// /healthz, /readyz, UI fallback) and runs it with graceful shutdown.
package httpserver

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// New returns a router with logging, panic recovery, a request body size cap
// and the health endpoints.
// Callers add their routes to it, e.g. router.Group("/api/v1").
//
// ui serves every unmatched GET (the Angular app and its client-side routes);
// pass nil for a binary without a UI. Unmatched /api/ paths and non-GET
// requests always get a JSON 404: {"error": "not found"}.
func New(log *slog.Logger, prod bool, ui http.Handler, checks ...Check) *gin.Engine {
	if prod {
		gin.SetMode(gin.ReleaseMode)
	}
	router := gin.New()
	// In prod Caddy proxies trader on loopback and sets X-Forwarded-For to the
	// client's address, so trust that header only from loopback. X-Real-IP is
	// not trusted: Caddy passes it through from the client unchanged.
	_ = router.SetTrustedProxies([]string{"127.0.0.1", "::1"}) // fixed valid IPs: cannot fail
	router.RemoteIPHeaders = []string{"X-Forwarded-For"}
	router.Use(recovery(log), requestLogger(log), limitBody)

	router.GET("/healthz", func(c *gin.Context) { c.String(http.StatusOK, "ok") })
	router.GET("/readyz", readyHandler(checks))

	router.NoRoute(func(c *gin.Context) {
		isRead := c.Request.Method == http.MethodGet || c.Request.Method == http.MethodHead
		if ui == nil || !isRead || strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.JSON(http.StatusNotFound, gin.H{"error": "not found"})
			return
		}
		c.Status(http.StatusOK) // gin pre-sets 404 in NoRoute
		ui.ServeHTTP(c.Writer, c.Request)
	})
	return router
}

// Run serves handler on addr until ctx is cancelled (Ctrl+C / SIGTERM), then
// shuts down gracefully, giving in-flight requests up to 10s to finish.
// A startup failure such as "address already in use" is returned immediately.
func Run(ctx context.Context, addr string, handler http.Handler) error {
	srv := &http.Server{
		Addr:              addr,
		Handler:           handler,
		ReadHeaderTimeout: 5 * time.Second,
	}

	failed := make(chan error, 1)
	go func() { failed <- srv.ListenAndServe() }()

	select {
	case err := <-failed:
		return fmt.Errorf("http server %s: %w", addr, err)
	case <-ctx.Done():
	}

	shutdownCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if err := srv.Shutdown(shutdownCtx); err != nil && !errors.Is(err, http.ErrServerClosed) {
		return fmt.Errorf("http shutdown: %w", err)
	}
	return nil
}
