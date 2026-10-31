package httpserver

import (
	"context"
	"fmt"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"
)

// Check is one named dependency that /readyz verifies.
type Check struct {
	Name string
	Fn   func(ctx context.Context) error
}

// PostgresCheck verifies the pool can reach the database.
func PostgresCheck(pool *pgxpool.Pool) Check {
	return Check{Name: "postgres", Fn: pool.Ping}
}

// NATSCheck verifies the NATS connection is currently up.
func NATSCheck(nc *nats.Conn) Check {
	return Check{Name: "nats", Fn: func(context.Context) error {
		if !nc.IsConnected() {
			return fmt.Errorf("not connected (status %s)", nc.Status())
		}
		return nil
	}}
}

// readyHandler runs every check (2s budget) and responds 200 if all pass,
// 503 otherwise, e.g. {"status":"ok","checks":{"postgres":"ok","nats":"ok"}}.
func readyHandler(checks []Check) gin.HandlerFunc {
	return func(c *gin.Context) {
		ctx, cancel := context.WithTimeout(c.Request.Context(), 2*time.Second)
		defer cancel()

		status, code := "ok", http.StatusOK
		results := make(map[string]string, len(checks))
		for _, check := range checks {
			if err := check.Fn(ctx); err != nil {
				results[check.Name] = err.Error()
				status, code = "unavailable", http.StatusServiceUnavailable
				continue
			}
			results[check.Name] = "ok"
		}
		c.JSON(code, gin.H{"status": status, "checks": results})
	}
}
