package account

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/accruett/trading/internal/user/auth"
)

// maxFieldLen caps api_key and api_secret (in characters).
const maxFieldLen = 128

var errFieldMsg = fmt.Sprintf("api_key and api_secret are required, at most %d characters", maxFieldLen)

// accountStore is the part of *Store the handlers use; tests pass a fake.
type accountStore interface {
	Save(ctx context.Context, userID int64, a Credentials) error
	List(ctx context.Context, userID int64) ([]Summary, error)
	Delete(ctx context.Context, userID int64, broker string) error
	SetMarketData(ctx context.Context, userID int64, broker string) error
}

// handler holds what the broker-account endpoints need; each method is one
// endpoint. The user always comes from the session (auth.CurrentUser), never
// from the request.
type handler struct {
	store   accountStore
	brokers []string // brokers a user can save credentials for, wired in cmd/
}

// RegisterRoutes adds /broker-accounts to a group that is behind
// auth.RequireUser. brokers lists the brokers a user can save credentials for;
// it lives in Go rather than a DB CHECK so adding a broker needs no migration.
func RegisterRoutes(authed *gin.RouterGroup, store accountStore, brokers []string) {
	h := &handler{store: store, brokers: brokers}
	g := authed.Group("/broker-accounts")
	g.GET("", h.list)
	g.PUT("/:broker", h.save)
	g.DELETE("/:broker", h.remove)
	g.PUT("/:broker/market-data", h.useForMarketData)
}

// summaryResponse is the API shape of a saved account. The secret is never
// returned, not even masked.
type summaryResponse struct {
	Broker     string    `json:"broker"`
	APIKey     string    `json:"api_key"`
	MarketData bool      `json:"market_data"`
	UpdatedAt  time.Time `json:"updated_at"`
}

type listResponse struct {
	Supported []string          `json:"supported"`
	Accounts  []summaryResponse `json:"accounts"`
}

type saveRequest struct {
	APIKey    string `json:"api_key"`
	APISecret string `json:"api_secret"`
}

// list returns the supported brokers and the user's saved accounts.
// GET /api/v1/broker-accounts
func (h *handler) list(c *gin.Context) {
	sums, err := h.store.List(c.Request.Context(), auth.CurrentUser(c).ID)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list broker accounts"})
		return
	}
	accounts := make([]summaryResponse, 0, len(sums))
	for _, s := range sums {
		accounts = append(accounts, summaryResponse(s))
	}
	c.JSON(http.StatusOK, listResponse{Supported: slices.Clone(h.brokers), Accounts: accounts})
}

// save creates or replaces the user's credentials for a broker.
// PUT /api/v1/broker-accounts/:broker
func (h *handler) save(c *gin.Context) {
	broker, ok := h.supportedParam(c)
	if !ok {
		return
	}
	var req saveRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid request body"})
		return
	}
	apiKey := strings.TrimSpace(req.APIKey)
	apiSecret := strings.TrimSpace(req.APISecret)
	if !validField(apiKey) || !validField(apiSecret) {
		c.JSON(http.StatusBadRequest, gin.H{"error": errFieldMsg})
		return
	}
	err := h.store.Save(c.Request.Context(), auth.CurrentUser(c).ID,
		Credentials{Broker: broker, APIKey: apiKey, APISecret: apiSecret})
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to save broker account"})
		return
	}
	c.Status(http.StatusNoContent)
}

// remove deletes the user's credentials for a broker.
// DELETE /api/v1/broker-accounts/:broker
func (h *handler) remove(c *gin.Context) {
	err := h.store.Delete(c.Request.Context(), auth.CurrentUser(c).ID, c.Param("broker"))
	switch {
	case errors.Is(err, ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "broker account not found"})
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to delete broker account"})
	default:
		c.Status(http.StatusNoContent)
	}
}

// useForMarketData makes the user's account for a broker the app's
// market-data account (the one marketd streams ticks from), replacing any
// other user's. Any logged-in user may do this: there are no roles yet.
// PUT /api/v1/broker-accounts/:broker/market-data
func (h *handler) useForMarketData(c *gin.Context) {
	broker, ok := h.supportedParam(c)
	if !ok {
		return
	}
	err := h.store.SetMarketData(c.Request.Context(), auth.CurrentUser(c).ID, broker)
	switch {
	case errors.Is(err, ErrNotFound):
		c.JSON(http.StatusNotFound, gin.H{"error": "broker account not found"})
	case err != nil:
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to set market data account"})
	default:
		c.Status(http.StatusNoContent)
	}
}

// supportedParam returns the :broker path parameter, or answers 404 when the
// broker is not supported.
func (h *handler) supportedParam(c *gin.Context) (string, bool) {
	broker := c.Param("broker")
	if !slices.Contains(h.brokers, broker) {
		c.JSON(http.StatusNotFound, gin.H{"error": "unsupported broker"})
		return "", false
	}
	return broker, true
}

func validField(s string) bool {
	return s != "" && utf8.RuneCountInString(s) <= maxFieldLen
}
