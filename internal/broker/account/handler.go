package account

import (
	"context"
	"errors"
	"fmt"
	"net/http"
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
}

// handler holds what the broker-account endpoints need; each method is one
// endpoint. The user always comes from the session (auth.CurrentUser), never
// from the request.
type handler struct {
	store accountStore
}

// RegisterRoutes adds /broker-accounts to a group that is behind
// auth.RequireUser.
func RegisterRoutes(authed *gin.RouterGroup, store accountStore) {
	h := &handler{store: store}
	g := authed.Group("/broker-accounts")
	g.GET("", h.list)
	g.PUT("/:broker", h.save)
	g.DELETE("/:broker", h.remove)
}

// summaryResponse is the API shape of a saved account. The secret is never
// returned, not even masked.
type summaryResponse struct {
	Broker    string    `json:"broker"`
	APIKey    string    `json:"api_key"`
	SecretSet bool      `json:"secret_set"`
	UpdatedAt time.Time `json:"updated_at"`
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
		// a row can't exist without a secret, so secret_set is always true
		accounts = append(accounts, summaryResponse{Broker: s.Broker, APIKey: s.APIKey, SecretSet: true, UpdatedAt: s.UpdatedAt})
	}
	c.JSON(http.StatusOK, listResponse{Supported: Supported(), Accounts: accounts})
}

// save creates or replaces the user's credentials for a broker.
// PUT /api/v1/broker-accounts/:broker
func (h *handler) save(c *gin.Context) {
	broker, ok := supportedParam(c)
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

// remove deletes the user's credentials for a broker. Unlike save it accepts
// any broker name, so rows for a broker that was later dropped from Supported
// (which list still returns) can be deleted.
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

// supportedParam returns the :broker path parameter, or answers 404 when the
// broker is not supported. Only save uses it; see remove.
func supportedParam(c *gin.Context) (string, bool) {
	broker := c.Param("broker")
	if !IsSupported(broker) {
		c.JSON(http.StatusNotFound, gin.H{"error": "unsupported broker"})
		return "", false
	}
	return broker, true
}

func validField(s string) bool {
	return s != "" && utf8.RuneCountInString(s) <= maxFieldLen
}
