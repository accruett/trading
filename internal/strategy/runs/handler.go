// Package runs serves the API for strategy runs, a strategy with its settings
// that trades live market data on paper or with real orders, and keeps the
// active ones going in engine.
package runs

import (
	"encoding/json"
	"errors"
	"net/http"
	"slices"
	"strconv"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// modePaper is the mode of a run whose fills are simulated.
const modePaper = "paper"

// maxSlippageBps is 5%, far more than a real fill loses: above it is a typo.
const maxSlippageBps = 500

// handler serves the strategy runs.
type handler struct {
	queries          *db.Queries
	strategyRegistry *strategy.Registry
}

// RegisterRoutes adds the strategy run endpoints to a group that is behind
// auth.RequireUser.
func RegisterRoutes(authed *gin.RouterGroup, queries *db.Queries, strategyRegistry *strategy.Registry) {
	h := &handler{queries: queries, strategyRegistry: strategyRegistry}
	authed.GET("/strategy-runs", h.list)
	authed.POST("/strategy-runs", h.create)
	authed.GET("/strategy-runs/:id", h.get)
	authed.POST("/strategy-runs/:id/stop", h.stop)
	authed.GET("/strategy-runs/:id/trades", h.listTrades)
}

// runResponse is the API shape of a strategy run.
type runResponse struct {
	ID                  int64           `json:"id"`
	Strategy            string          `json:"strategy"`
	Mode                string          `json:"mode"` // paper or live
	Params              json.RawMessage `json:"params"`
	InstrumentIDs       []int64         `json:"instrument_ids"`
	AmountPerTradePaise int64           `json:"amount_per_trade_paise"`
	SlippageBps         *int64          `json:"slippage_bps"` // 5 is 0.05%; null for live
	MaxTradesPerDay     int64           `json:"max_trades_per_day"`
	MaxTotalAmountPaise int64           `json:"max_total_amount_paise"`
	CreatedAt           time.Time       `json:"created_at"`
	StoppedAt           *time.Time      `json:"stopped_at"` // null while it is active
	Status              string          `json:"status"`     // starting, running, not_responding or stopped
	LastHeartbeatAt     *time.Time      `json:"last_heartbeat_at"`
}

// newResponse maps a strategy_runs row to its API shape.
func newResponse(r db.StrategyRun) runResponse {
	return runResponse{
		ID:                  r.ID,
		Strategy:            r.Strategy,
		Mode:                r.Mode,
		Params:              r.Params,
		InstrumentIDs:       r.InstrumentIds,
		AmountPerTradePaise: r.AmountPerTradePaise,
		SlippageBps:         r.SlippageBps,
		MaxTradesPerDay:     r.MaxTradesPerDay,
		MaxTotalAmountPaise: r.MaxTotalAmountPaise,
		CreatedAt:           r.CreatedAt,
		StoppedAt:           r.StoppedAt,
		Status:              status(r, time.Now()),
		LastHeartbeatAt:     r.LastHeartbeatAt,
	}
}

// status says how the run r is doing at now, from its heartbeat.
func status(r db.StrategyRun, now time.Time) string {
	switch {
	case r.StoppedAt != nil:
		return "stopped"
	case r.LastHeartbeatAt == nil:
		return "starting"
	case now.Sub(*r.LastHeartbeatAt) < 3*beatInterval:
		return "running"
	default:
		return "not_responding"
	}
}

// list returns every strategy run, newest first.
// GET /api/v1/strategy-runs
func (h *handler) list(c *gin.Context) {
	rows, err := h.queries.ListStrategyRuns(c.Request.Context())
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list strategy runs"})
		return
	}
	out := make([]runResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, newResponse(r))
	}
	c.JSON(http.StatusOK, gin.H{"strategy_runs": out})
}

// createRequest is the body of POST /strategy-runs.
type createRequest struct {
	Strategy            string          `json:"strategy"`
	Mode                string          `json:"mode"` // only paper until order management is built
	Params              json.RawMessage `json:"params"`
	InstrumentIDs       []int64         `json:"instrument_ids"`
	AmountPerTradePaise int64           `json:"amount_per_trade_paise"` // buys as many whole shares as it pays for
	SlippageBps         int64           `json:"slippage_bps"`           // how much worse each fill is; 5 is 0.05%
	MaxTradesPerDay     int64           `json:"max_trades_per_day"`     // those closed since included
	MaxTotalAmountPaise int64           `json:"max_total_amount_paise"` // in open trades at once
}

// create saves a strategy run, active from now on, and returns it.
// POST /api/v1/strategy-runs
func (h *handler) create(c *gin.Context) {
	var req createRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	row, msg := h.parseRequest(req)
	if msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return
	}

	ctx := c.Request.Context()
	tradable, err := h.queries.TradableUniverseIDs(ctx)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load the universe"})
		return
	}
	for _, id := range row.InstrumentIds {
		if !slices.Contains(tradable, id) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "every instrument must be in the universe and not an index"})
			return
		}
	}

	saved, err := h.queries.CreateStrategyRun(ctx, row)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save the strategy run"})
		return
	}
	c.JSON(http.StatusCreated, newResponse(saved))
}

// parseRequest checks everything in req that needs no database and returns the
// row to save; msg says what is wrong with req.
func (h *handler) parseRequest(req createRequest) (row db.CreateStrategyRunParams, msg string) {
	if req.Mode != modePaper {
		return row, "mode must be paper: live trading is not built yet"
	}
	if len(req.InstrumentIDs) == 0 {
		return row, "choose at least one instrument"
	}
	if req.AmountPerTradePaise <= 0 {
		return row, "amount per trade must be more than 0"
	}
	if req.SlippageBps < 0 || req.SlippageBps > maxSlippageBps {
		return row, "slippage must be between 0 and 5 percent"
	}
	if req.MaxTradesPerDay <= 0 {
		return row, "max trades per day must be more than 0"
	}
	if req.MaxTotalAmountPaise < req.AmountPerTradePaise {
		return row, "max total amount must be at least the amount per trade"
	}
	slices.Sort(req.InstrumentIDs)
	ids := slices.Compact(req.InstrumentIDs) // the same instrument twice would give every entry twice

	// Building the strategy checks its name and params; it is not kept.
	if _, err := h.strategyRegistry.BuildStrategy(req.Strategy, req.Params, ids, candle.NewCache()); err != nil {
		return row, err.Error()
	}
	return db.CreateStrategyRunParams{
		Strategy:            req.Strategy,
		Mode:                req.Mode,
		Params:              req.Params,
		InstrumentIds:       ids,
		AmountPerTradePaise: req.AmountPerTradePaise,
		SlippageBps:         &req.SlippageBps,
		MaxTradesPerDay:     req.MaxTradesPerDay,
		MaxTotalAmountPaise: req.MaxTotalAmountPaise,
	}, ""
}

// get returns one strategy run.
// GET /api/v1/strategy-runs/:id
func (h *handler) get(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	row, err := h.queries.GetStrategyRun(c.Request.Context(), id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		c.JSON(http.StatusNotFound, gin.H{"error": "strategy run not found"})
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load the strategy run"})
	default:
		c.JSON(http.StatusOK, newResponse(row))
	}
}

// stop ends a strategy run for good; a stopped one is never started again.
// POST /api/v1/strategy-runs/:id/stop
func (h *handler) stop(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	n, err := h.queries.StopStrategyRun(c.Request.Context(), id)
	switch {
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to stop the strategy run"})
	case n == 0:
		c.JSON(http.StatusNotFound, gin.H{"error": "no active strategy run with this id"})
	default:
		c.Status(http.StatusNoContent)
	}
}

// tradeResponse is the API shape of one trade. The exit fields, the charges
// and the P&L are null while it is open.
type tradeResponse struct {
	ID              int64      `json:"id"`
	Segment         string     `json:"segment"` // the same symbol can be in two, e.g. NSE_EQ and BSE_EQ
	Tradingsymbol   string     `json:"tradingsymbol"`
	Side            string     `json:"side"`     // long or short
	Quantity        int64      `json:"quantity"` // whole shares
	SignalAt        time.Time  `json:"signal_at"`
	EnteredAt       time.Time  `json:"entered_at"`
	EntryPricePaise int64      `json:"entry_price_paise"`
	EntryReason     string     `json:"entry_reason"`
	StopPaise       int64      `json:"stop_paise"` // 0 means none
	ExitedAt        *time.Time `json:"exited_at"`
	ExitPricePaise  *int64     `json:"exit_price_paise"`
	ExitReason      *string    `json:"exit_reason"`
	ChargesPaise    *int64     `json:"charges_paise"` // brokerage, taxes and fees
	PnLPaise        *int64     `json:"pnl_paise"`     // of all its shares, after charges
	PnLPercent      *float64   `json:"pnl_percent"`   // pnl_paise as a part of the entry value
}

// totalsResponse is the API shape of how a run has done so far: its closed
// trades, after charges.
type totalsResponse struct {
	ClosedTrades int64 `json:"closed_trades"`
	OpenTrades   int64 `json:"open_trades"` // in none of the other numbers
	PnLPaise     int64 `json:"pnl_paise"`
	ChargesPaise int64 `json:"charges_paise"`
}

// newTotals sums up trades.
func newTotals(trades []tradeResponse) totalsResponse {
	var out totalsResponse
	for _, t := range trades {
		if t.PnLPaise == nil || t.ChargesPaise == nil {
			out.OpenTrades++
			continue
		}
		out.ClosedTrades++
		out.PnLPaise += *t.PnLPaise
		out.ChargesPaise += *t.ChargesPaise
	}
	return out
}

// newTradeResponse maps a trade's row to its API shape.
func newTradeResponse(r db.ListStrategyRunTradesRow) tradeResponse {
	out := tradeResponse{
		ID:              r.ID,
		Segment:         r.Segment,
		Tradingsymbol:   r.Tradingsymbol,
		Side:            r.Side,
		Quantity:        r.Quantity,
		SignalAt:        r.SignalAt,
		EnteredAt:       r.EnteredAt,
		EntryPricePaise: r.EntryPricePaise,
		EntryReason:     r.EntryReason,
		StopPaise:       r.StopPaise,
		ExitedAt:        r.ExitedAt,
		ExitPricePaise:  r.ExitPricePaise,
		ExitReason:      r.ExitReason,
	}
	if r.ExitPricePaise != nil && r.ExitedAt != nil {
		pnl, charges := strategy.PnLPaise(strategy.Side(r.Side), r.Quantity, r.EntryPricePaise, *r.ExitPricePaise, r.EnteredAt, *r.ExitedAt)
		percent := float64(pnl) / float64(r.Quantity*r.EntryPricePaise) * 100
		out.ChargesPaise, out.PnLPaise, out.PnLPercent = &charges, &pnl, &percent
	}
	return out
}

// listTrades returns every trade of a strategy run, newest first, and their
// totals; no trades if the run does not exist.
// GET /api/v1/strategy-runs/:id/trades
func (h *handler) listTrades(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	rows, err := h.queries.ListStrategyRunTrades(c.Request.Context(), id)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list the trades"})
		return
	}
	out := make([]tradeResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, newTradeResponse(r))
	}
	c.JSON(http.StatusOK, gin.H{"trades": out, "totals": newTotals(out)})
}

// idParam parses the :id path parameter, answering 400 when it is not a
// positive integer.
func idParam(c *gin.Context) (int64, bool) {
	id, err := strconv.ParseInt(c.Param("id"), 10, 64)
	if err != nil || id <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "id must be a positive integer"})
		return 0, false
	}
	return id, true
}
