package httpserver

import (
	"io"
	"log/slog"
	"net/http"
	"runtime/debug"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
)

// maxBodyBytes caps every request body. API bodies are small JSON; this stops
// a client from making a handler buffer and decode an arbitrarily large body.
const maxBodyBytes = 64 << 10

// limitBody makes reads past maxBodyBytes fail with *http.MaxBytesError, so
// binding an oversized body returns an error instead of reading it all.
func limitBody(c *gin.Context) {
	if c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(c.Writer, c.Request.Body, maxBodyBytes)
	}
	c.Next()
}

// recovery turns a handler panic into a logged 500 with a stack trace.
func recovery(log *slog.Logger) gin.HandlerFunc {
	return gin.CustomRecoveryWithWriter(io.Discard, func(c *gin.Context, rec any) {
		log.Error("http handler panicked", "panic", rec, "method", c.Request.Method,
			"path", c.Request.URL.Path, "stack", string(debug.Stack()))
		c.AbortWithStatusJSON(http.StatusInternalServerError, gin.H{"error": "internal server error"})
	})
}

// requestLogger logs one line per request. API calls log at info, static UI
// at debug, probes not at all; 4xx/5xx are raised to warn/error.
func requestLogger(log *slog.Logger) gin.HandlerFunc {
	return func(c *gin.Context) {
		start := time.Now()
		c.Next()

		p := c.Request.URL.Path
		if p == "/healthz" || p == "/readyz" {
			return
		}
		status := c.Writer.Status()
		level := slog.LevelDebug
		switch {
		case status >= 500:
			level = slog.LevelError
		case status >= 400:
			level = slog.LevelWarn
		case strings.HasPrefix(p, "/api/"):
			level = slog.LevelInfo
		}

		attrs := []slog.Attr{
			slog.String("method", c.Request.Method),
			slog.String("path", p),
			slog.Int("status", status),
			slog.Duration("duration", time.Since(start)),
			slog.String("ip", c.ClientIP()),
		}
		if len(c.Errors) > 0 {
			attrs = append(attrs, slog.String("errors", c.Errors.String()))
		}
		log.LogAttrs(c.Request.Context(), level, "http request", attrs...)
	}
}
