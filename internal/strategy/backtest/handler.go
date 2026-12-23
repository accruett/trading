package backtest

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/market/calendar"
	"github.com/accruett/trading/internal/market/candle"
	"github.com/accruett/trading/internal/strategy"
)

// handler serves the saved backtests and the strategies they can use.
type handler struct {
	pool             *pgxpool.Pool
	queries          *db.Queries
	strategyRegistry *strategy.Registry
	running          sync.Map // ids of the backtests running or being changed now
}

// RegisterRoutes adds the backtest endpoints to a group that is behind
// auth.RequireUser.
func RegisterRoutes(authed *gin.RouterGroup, pool *pgxpool.Pool, strategyRegistry *strategy.Registry) {
	h := &handler{pool: pool, queries: db.New(pool), strategyRegistry: strategyRegistry}
	authed.GET("/strategies", h.listStrategies)
	authed.GET("/backtests", h.list)
	authed.POST("/backtests", h.create)
	authed.GET("/backtests/:id", h.get)
	authed.PUT("/backtests/:id", h.update)
	authed.DELETE("/backtests/:id", h.remove)
	authed.POST("/backtests/:id/run", h.run)
	authed.GET("/backtests/:id/trades", h.listTrades)
}

// backtestResponse is the API shape of a saved backtest.
type backtestResponse struct {
	ID                  int64           `json:"id"`
	Strategy            string          `json:"strategy"`
	Params              json.RawMessage `json:"params"`
	InstrumentIDs       []int64         `json:"instrument_ids"`
	FromDate            string          `json:"from_date"` // YYYY-MM-DD
	ToDate              string          `json:"to_date"`   // YYYY-MM-DD, included
	AmountPerTradePaise int64           `json:"amount_per_trade_paise"`
	SlippageBps         int64           `json:"slippage_bps"` // 5 is 0.05%
	CreatedAt           time.Time       `json:"created_at"`
}

// newResponse maps a backtests row to its API shape.
func newResponse(b db.Backtest) backtestResponse {
	return backtestResponse{
		ID:                  b.ID,
		Strategy:            b.Strategy,
		Params:              b.Params,
		InstrumentIDs:       b.InstrumentIds,
		FromDate:            b.FromDate.Format(time.DateOnly),
		ToDate:              b.ToDate.Format(time.DateOnly),
		AmountPerTradePaise: b.AmountPerTradePaise,
		SlippageBps:         b.SlippageBps,
		CreatedAt:           b.CreatedAt,
	}
}

// strategyResponse is the API shape of a strategy a backtest can use.
type strategyResponse struct {
	Name   string           `json:"name"`
	Fields []strategy.Field `json:"fields"` // the params a form asks for
}

// listStrategies returns the strategies a backtest can use, by name.
// GET /api/v1/strategies
func (h *handler) listStrategies(c *gin.Context) {
	names := h.strategyRegistry.Names()
	out := make([]strategyResponse, 0, len(names))
	for _, name := range names {
		out = append(out, strategyResponse{Name: name, Fields: h.strategyRegistry.Fields(name)})
	}
	c.JSON(http.StatusOK, gin.H{"strategies": out})
}

// list returns every saved backtest, newest first.
// GET /api/v1/backtests
func (h *handler) list(c *gin.Context) {
	rows, err := h.queries.ListBacktests(c.Request.Context())
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list backtests"})
		return
	}
	out := make([]backtestResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, newResponse(r))
	}
	c.JSON(http.StatusOK, gin.H{"backtests": out})
}

// maxSlippageBps is 5%, far more than a real fill loses: above it is a typo.
const maxSlippageBps = 500

// settingsRequest is the body of POST /backtests and PUT /backtests/:id.
type settingsRequest struct {
	Strategy            string          `json:"strategy"`
	Params              json.RawMessage `json:"params"`
	InstrumentIDs       []int64         `json:"instrument_ids"`
	FromDate            string          `json:"from_date"`              // YYYY-MM-DD
	ToDate              string          `json:"to_date"`                // YYYY-MM-DD, included
	AmountPerTradePaise int64           `json:"amount_per_trade_paise"` // buys as many whole shares as it pays for
	SlippageBps         int64           `json:"slippage_bps"`           // how much worse each fill is; 5 is 0.05%
}

// create saves a backtest and returns it.
// POST /api/v1/backtests
func (h *handler) create(c *gin.Context) {
	row, ok := h.readSettings(c)
	if !ok {
		return
	}
	saved, err := h.queries.CreateBacktest(c.Request.Context(), row)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save the backtest"})
		return
	}
	c.JSON(http.StatusCreated, newResponse(saved))
}

// update replaces the settings of a backtest, deletes the trades of its last
// run, which belong to the old ones, and returns it. A running backtest is
// refused: its run would save trades of the old settings.
// PUT /api/v1/backtests/:id
func (h *handler) update(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if _, busy := h.running.LoadOrStore(id, true); busy {
		c.JSON(http.StatusConflict, gin.H{"error": "this backtest is running: change it when it has finished"})
		return
	}
	defer h.running.Delete(id)

	row, ok := h.readSettings(c)
	if !ok {
		return
	}
	ctx := c.Request.Context()
	var saved db.Backtest
	err := pgx.BeginFunc(ctx, h.pool, func(tx pgx.Tx) error {
		q := db.New(tx)
		var err error
		saved, err = q.UpdateBacktest(ctx, db.UpdateBacktestParams{
			ID:                  id,
			Strategy:            row.Strategy,
			Params:              row.Params,
			InstrumentIds:       row.InstrumentIds,
			FromDate:            row.FromDate,
			ToDate:              row.ToDate,
			AmountPerTradePaise: row.AmountPerTradePaise,
			SlippageBps:         row.SlippageBps,
		})
		if err != nil {
			return err
		}
		return q.DeleteBacktestTrades(ctx, id)
	})
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		c.JSON(http.StatusNotFound, gin.H{"error": "backtest not found"})
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save the backtest"})
	default:
		c.JSON(http.StatusOK, newResponse(saved))
	}
}

// readSettings reads and checks the request body and returns the row to save.
// When something is wrong it answers the request itself and ok is false.
func (h *handler) readSettings(c *gin.Context) (row db.CreateBacktestParams, ok bool) {
	var req settingsRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return row, false
	}
	row, msg := h.parseSettings(req)
	if msg != "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": msg})
		return row, false
	}

	tradable, err := h.queries.TradableUniverseIDs(c.Request.Context())
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load the universe"})
		return row, false
	}
	for _, id := range row.InstrumentIds {
		if !slices.Contains(tradable, id) {
			c.JSON(http.StatusBadRequest, gin.H{"error": "every instrument must be in the universe and not an index"})
			return row, false
		}
	}
	return row, true
}

// parseSettings checks everything in req that needs no database and returns the
// row to save; msg says what is wrong with req.
func (h *handler) parseSettings(req settingsRequest) (row db.CreateBacktestParams, msg string) {
	from, err := time.Parse(time.DateOnly, req.FromDate)
	if err != nil {
		return row, "from_date must be a date like 2026-12-01"
	}
	to, err := time.Parse(time.DateOnly, req.ToDate)
	if err != nil {
		return row, "to_date must be a date like 2026-12-01"
	}
	if !calendar.DayStart(to).Before(calendar.DayStart(time.Now())) {
		return row, "to_date must be before today"
	}
	if to.Before(from) {
		return row, "to_date must not be before from_date"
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
	slices.Sort(req.InstrumentIDs)
	ids := slices.Compact(req.InstrumentIDs) // the same instrument twice would give every entry twice

	// Building the strategy checks its name and params; it is not kept.
	if _, err := h.buildStrategy(req.Strategy, req.Params, ids, candle.NewCache()); err != nil {
		return row, err.Error()
	}
	return db.CreateBacktestParams{
		Strategy:            req.Strategy,
		Params:              req.Params,
		InstrumentIds:       ids,
		FromDate:            from,
		ToDate:              to,
		AmountPerTradePaise: req.AmountPerTradePaise,
		SlippageBps:         req.SlippageBps,
	}, ""
}

// buildStrategy builds the strategy name, or says what is wrong with its
// params, a missing or unknown name included.
func (h *handler) buildStrategy(name string, params json.RawMessage, instrumentIDs []int64, cache *candle.Cache) (strategy.Strategy, error) {
	s, err := h.strategyRegistry.BuildStrategy(name, params, instrumentIDs, cache)
	if err != nil {
		return nil, err
	}
	if err := checkParamNames(params, h.strategyRegistry.Fields(name)); err != nil {
		return nil, err
	}
	return s, nil
}

// checkParamNames returns an error when params does not have exactly the
// names in fields, each with a value. Go's JSON decoding ignores an unknown
// name, the case of a name, a missing one and a null, so the strategy itself
// cannot tell.
func checkParamNames(params json.RawMessage, fields []strategy.Field) error {
	var got map[string]json.RawMessage
	if err := json.Unmarshal(params, &got); err != nil {
		return errors.New("params must be a JSON object")
	}
	for _, f := range fields {
		if v, ok := got[f.Name]; !ok || string(v) == "null" {
			return fmt.Errorf("params: %s is missing", f.Name)
		}
		delete(got, f.Name)
	}
	for name := range got {
		return fmt.Errorf("params: unknown name %q", name)
	}
	return nil
}

// get returns one backtest.
// GET /api/v1/backtests/:id
func (h *handler) get(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	row, err := h.queries.GetBacktest(c.Request.Context(), id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		c.JSON(http.StatusNotFound, gin.H{"error": "backtest not found"})
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load the backtest"})
	default:
		c.JSON(http.StatusOK, newResponse(row))
	}
}

// remove deletes one backtest.
// DELETE /api/v1/backtests/:id
func (h *handler) remove(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	n, err := h.queries.DeleteBacktest(c.Request.Context(), id)
	switch {
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete the backtest"})
	case n == 0:
		c.JSON(http.StatusNotFound, gin.H{"error": "backtest not found"})
	default:
		c.Status(http.StatusNoContent)
	}
}

// run runs one saved backtest and answers when it has finished. A backtest
// already running is refused, so two runs never save trades for it at once.
// POST /api/v1/backtests/:id/run
func (h *handler) run(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	if _, busy := h.running.LoadOrStore(id, true); busy {
		c.JSON(http.StatusConflict, gin.H{"error": "this backtest is already running or being changed"})
		return
	}
	defer h.running.Delete(id)

	ctx := c.Request.Context()
	row, err := h.queries.GetBacktest(ctx, id)
	switch {
	case errors.Is(err, pgx.ErrNoRows):
		c.JSON(http.StatusNotFound, gin.H{"error": "backtest not found"})
		return
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to load the backtest"})
		return
	}

	err = h.execute(ctx, row)
	switch {
	case errors.Is(err, errCannotRun):
		c.JSON(http.StatusUnprocessableEntity, gin.H{"error": err.Error()})
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "the backtest failed"})
	default:
		c.Status(http.StatusNoContent)
	}
}

// tradeResponse is the API shape of one saved trade. The exit fields,
// the charges and the P&L are null when it was still open at the end of the run.
type tradeResponse struct {
	ID              int64      `json:"id"`
	Segment         string     `json:"segment"` // the same symbol can be in two, e.g. NSE_EQ and BSE_EQ
	Tradingsymbol   string     `json:"tradingsymbol"`
	Side            string     `json:"side"` // long or short
	EnteredAt       time.Time  `json:"entered_at"`
	EntryPricePaise int64      `json:"entry_price_paise"`
	EntryReason     string     `json:"entry_reason"`
	ExitedAt        *time.Time `json:"exited_at"`
	ExitPricePaise  *int64     `json:"exit_price_paise"`
	ExitReason      *string    `json:"exit_reason"`
	Quantity        int64      `json:"quantity"`      // whole shares
	ChargesPaise    *int64     `json:"charges_paise"` // brokerage, taxes and fees
	PnLPaise        *int64     `json:"pnl_paise"`     // of all its shares, after charges
	PnLPercent      *float64   `json:"pnl_percent"`   // pnl_paise as a part of the entry value
}

// newTradeResponse maps a trade's row to its API shape.
func newTradeResponse(r db.ListBacktestTradesRow) tradeResponse {
	out := tradeResponse{
		ID:              r.ID,
		Segment:         r.Segment,
		Tradingsymbol:   r.Tradingsymbol,
		Side:            r.Side,
		EnteredAt:       r.EnteredAt,
		EntryPricePaise: r.EntryPricePaise,
		EntryReason:     r.EntryReason,
		ExitedAt:        r.ExitedAt,
		ExitPricePaise:  r.ExitPricePaise,
		ExitReason:      r.ExitReason,
		Quantity:        r.Quantity,
	}
	if r.ExitPricePaise != nil && r.ExitedAt != nil {
		buy, sell := r.Quantity*r.EntryPricePaise, r.Quantity*(*r.ExitPricePaise)
		if strategy.Side(r.Side) == strategy.Short { // sells first, buys back later
			buy, sell = sell, buy
		}
		intraday := calendar.DayStart(r.EnteredAt).Equal(calendar.DayStart(*r.ExitedAt))
		charges := chargesPaise(buy, sell, intraday)
		pnl := sell - buy - charges
		percent := float64(pnl) / float64(r.Quantity*r.EntryPricePaise) * 100
		out.ChargesPaise, out.PnLPaise, out.PnLPercent = &charges, &pnl, &percent
	}
	return out
}

// listTrades returns the trades of a backtest's last finished run, by entry
// time, and its stats; no trades if it has not run or does not exist, and null
// stats when none has closed.
// GET /api/v1/backtests/:id/trades
func (h *handler) listTrades(c *gin.Context) {
	id, ok := idParam(c)
	if !ok {
		return
	}
	rows, err := h.queries.ListBacktestTrades(c.Request.Context(), id)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list the trades"})
		return
	}
	out := make([]tradeResponse, 0, len(rows))
	for _, r := range rows {
		out = append(out, newTradeResponse(r))
	}
	c.JSON(http.StatusOK, gin.H{"trades": out, "stats": newStats(out)})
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
