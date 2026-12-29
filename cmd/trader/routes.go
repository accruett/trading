package main

import (
	"log/slog"
	"maps"
	"slices"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5/pgxpool"
	"github.com/nats-io/nats.go"

	"github.com/accruett/trading/internal/ai/assistant"
	"github.com/accruett/trading/internal/ai/mcpserver"
	"github.com/accruett/trading/internal/ai/tools"
	"github.com/accruett/trading/internal/broker/account"
	"github.com/accruett/trading/internal/broker/session"
	"github.com/accruett/trading/internal/broker/zerodha"
	"github.com/accruett/trading/internal/config"
	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/market/quote"
	"github.com/accruett/trading/internal/market/ticker"
	"github.com/accruett/trading/internal/market/universe"
	"github.com/accruett/trading/internal/strategy"
	"github.com/accruett/trading/internal/strategy/backtest"
	"github.com/accruett/trading/internal/strategy/collection/macross"
	"github.com/accruett/trading/internal/strategy/runs"
	"github.com/accruett/trading/internal/system/heartbeat"
	"github.com/accruett/trading/internal/system/jobs"
	"github.com/accruett/trading/internal/system/logs"
	"github.com/accruett/trading/internal/user/auth"
	"github.com/accruett/trading/internal/user/oauth"
)

// registerRoutes mounts every feature's API under /api/v1, one line per
// feature. /healthz and /readyz live on router itself, so they stay public.
func registerRoutes(router *gin.Engine, cfg config.Trader, pool *pgxpool.Pool, queries *db.Queries, nc *nats.Conn, quotes *quote.Cache, log *slog.Logger) error {
	api := router.Group("/api/v1", auth.CrossOrigin())
	auth.RegisterRoutes(api, queries, queries, cfg.IsProd(), time.Now)

	authed := api.Group("", auth.RequireUser(queries)) // everything below needs a login
	heartbeat.RegisterRoutes(authed, queries)
	jobs.RegisterRoutes(authed, nc)
	logs.RegisterRoutes(authed, queries)
	candle.RegisterRoutes(authed, queries)
	quote.RegisterRoutes(authed, quotes, queries)
	ticker.RegisterRoutes(authed, queries)
	universe.RegisterRoutes(authed, queries, zerodha.BrokerName)
	strategyRegistry, err := newStrategyRegistry()
	if err != nil {
		return err
	}
	backtest.RegisterRoutes(authed, pool, strategyRegistry)
	runs.RegisterRoutes(authed, queries, strategyRegistry)
	logins := brokerLogins()
	accounts := account.NewStore(pool, cfg.SecretsKey.Key())
	account.RegisterRoutes(authed, accounts, slices.Sorted(maps.Keys(logins)))
	sessions := session.NewStore(queries, cfg.SecretsKey.Key())
	session.RegisterRoutes(authed, sessions, accounts, logins, cfg.IsProd(), time.Now)

	aiTools := tools.All(queries, zerodha.BrokerName)
	if cfg.ClaudeAPIKey != "" {
		provider, err := newProvider(cfg, aiTools, log.With("component", "claude"))
		if err != nil {
			return err
		}
		assistant.RegisterRoutes(authed, assistant.New(provider, queries, log.With("component", "assistant")))
	} else {
		log.Info("assistant off: CLAUDE_API_KEY not set")
	}

	if cfg.PublicURL != "" {
		oauth.RegisterRoutes(router, authed, queries, cfg.PublicURL, cfg.IsProd())
		// MCP takes an OAuth access token, not the session cookie: on api, not authed.
		mcp := mcpserver.Handler(aiTools, log.With("component", "mcp"))
		api.Any("/mcp", gin.WrapH(oauth.RequireToken(queries, cfg.PublicURL, log)(mcp)))
	}

	return nil
}

// brokerLogins maps each broker a user can log in to onto its session.Factory.
// It is the one list of supported brokers: its keys are also the brokers a
// user can save credentials for (account.RegisterRoutes).
func brokerLogins() map[string]session.Factory {
	return map[string]session.Factory{
		zerodha.BrokerName: zerodha.New,
	}
}

// newStrategyRegistry returns the registry of strategies a user can pick.
func newStrategyRegistry() (*strategy.Registry, error) {
	r := strategy.NewRegistry()
	if err := r.Register("macross", macross.Definition); err != nil {
		return nil, err
	}
	return r, nil
}
