// Package db is everything Postgres: pool, migrations and sqlc queries.
// Only pool.go and migrate.go are hand-written; run `make sqlc` for the rest.
package db

import (
	"context"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/accruett/trading/internal/config"
)

// Connect creates a connection pool and checks that Postgres is reachable.
// appName shows up in pg_stat_activity, which makes debugging much easier.
func Connect(ctx context.Context, cfg config.DB, appName string) (*pgxpool.Pool, error) {
	pgCfg, err := pgxpool.ParseConfig(cfg.URL)
	if err != nil {
		return nil, fmt.Errorf("parse DB_URL: %w", err)
	}
	pgCfg.MaxConns = cfg.MaxConns
	pgCfg.MaxConnIdleTime = 5 * time.Minute    // close idle conns before firewalls/NAT silently drop them
	pgCfg.HealthCheckPeriod = 30 * time.Second // find and replace broken conns quickly
	pgCfg.ConnConfig.RuntimeParams["application_name"] = appName
	pgCfg.ConnConfig.RuntimeParams["timezone"] = config.IST.String()

	pool, err := pgxpool.NewWithConfig(ctx, pgCfg)
	if err != nil {
		return nil, fmt.Errorf("create pool: %w", err)
	}

	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		pool.Close()
		return nil, fmt.Errorf("ping postgres: %w", err)
	}
	return pool, nil
}
