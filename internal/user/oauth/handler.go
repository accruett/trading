// Package oauth lets known apps (Claude) call the MCP endpoint for a user who
// approved them: OAuth 2.1 on top of the app login.
package oauth

import (
	"errors"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/jackc/pgx/v5"

	"github.com/accruett/trading/internal/db"
	"github.com/accruett/trading/internal/user/auth"
)

// mcpPath is the only endpoint the tokens work on.
const mcpPath = "/api/v1/mcp"

// handler holds what the OAuth endpoints need; each method is one endpoint.
type handler struct {
	publicURL string
	clients   []client
	queries   *db.Queries
}

// RegisterRoutes adds the OAuth endpoints. They sit on the root router because
// clients look for /.well-known at the root of the domain; consent and
// connections go on authed, which must be behind auth.RequireUser.
func RegisterRoutes(router *gin.Engine, authed *gin.RouterGroup, queries *db.Queries, publicURL string, prod bool) {
	h := &handler{publicURL: publicURL, clients: knownClients(prod), queries: queries}
	g := router.Group("", allowAnyOrigin)
	routes := []struct {
		method, path string
		handle       gin.HandlerFunc
	}{
		{http.MethodGet, "/.well-known/oauth-protected-resource" + mcpPath, h.resourceMetadata},
		{http.MethodGet, "/.well-known/oauth-authorization-server", h.serverMetadata},
		{http.MethodPost, "/oauth/register", h.register},
		{http.MethodPost, "/oauth/token", h.token},
	}
	for _, rt := range routes {
		g.Handle(rt.method, rt.path, rt.handle)
		g.OPTIONS(rt.path) // the preflight; allowAnyOrigin answers it
	}
	authed.GET("/oauth/consent", h.consent)
	authed.POST("/oauth/consent", h.approve)
	authed.GET("/oauth/connections", h.connections)
	authed.DELETE("/oauth/connections/:client", h.disconnect)
}

// allowAnyOrigin lets browser-based clients (MCP Inspector) call the OAuth
// endpoints from another origin. Safe because these endpoints never read the
// session cookie, and no credentials are allowed.
func allowAnyOrigin(c *gin.Context) {
	h := c.Writer.Header()
	h.Set("Access-Control-Allow-Origin", "*")
	h.Set("Access-Control-Allow-Methods", "GET, POST, OPTIONS")
	h.Set("Access-Control-Allow-Headers", "Content-Type, MCP-Protocol-Version")
	if c.Request.Method == http.MethodOptions {
		c.AbortWithStatus(http.StatusNoContent)
		return
	}
	c.Next()
}

// resourceMetadata tells a client which server issues tokens for the MCP
// endpoint (RFC 9728).
// GET /.well-known/oauth-protected-resource/api/v1/mcp
func (h *handler) resourceMetadata(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"resource":              h.publicURL + mcpPath,
		"authorization_servers": []string{h.publicURL},
	})
}

// serverMetadata tells a client where to register, send the user to approve,
// and get tokens (RFC 8414). Written as gin.H: the MCP SDK's struct would add
// an empty jwks_uri.
// GET /.well-known/oauth-authorization-server
func (h *handler) serverMetadata(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"issuer":                                h.publicURL,
		"authorization_endpoint":                h.publicURL + "/connect",
		"token_endpoint":                        h.publicURL + "/oauth/token",
		"registration_endpoint":                 h.publicURL + "/oauth/register",
		"response_types_supported":              []string{"code"},
		"grant_types_supported":                 []string{"authorization_code", "refresh_token"},
		"code_challenge_methods_supported":      []string{"S256"},
		"token_endpoint_auth_methods_supported": []string{"none"},
	})
}

// registerRequest is the part of a client registration (RFC 7591) that we
// read; everything else the client sends is ignored.
type registerRequest struct {
	RedirectURIs []string `json:"redirect_uris"`
}

// register answers a client's self-registration with the known client that
// owns one of its redirect URLs. Nothing is stored.
// POST /oauth/register
func (h *handler) register(c *gin.Context) {
	var req registerRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_client_metadata"})
		return
	}
	for _, uri := range req.RedirectURIs {
		if cl, ok := clientByRedirect(h.clients, uri); ok {
			c.JSON(http.StatusCreated, gin.H{
				"client_id":                  cl.ID,
				"client_name":                cl.Name,
				"redirect_uris":              cl.RedirectURIs,
				"token_endpoint_auth_method": "none",
				"grant_types":                []string{"authorization_code", "refresh_token"},
				"response_types":             []string{"code"},
			})
			return
		}
	}
	c.JSON(http.StatusBadRequest, gin.H{
		"error":             "invalid_redirect_uri",
		"error_description": "no known client uses this redirect URL",
	})
}

// consent tells the /connect page which app is asking, or why the request is
// refused.
// GET /api/v1/oauth/consent?<the query /connect got>
func (h *handler) consent(c *gin.Context) {
	var req authorizeRequest
	_ = c.ShouldBindQuery(&req) // string fields only: it cannot fail
	cl, err := req.check(h.clients)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{"client_name": cl.Name})
}

// approve issues a one-time code for the logged-in user and returns the URL
// that hands it to the client. The page sends the same query as to consent.
// POST /api/v1/oauth/consent?<the query /connect got>
func (h *handler) approve(c *gin.Context) {
	var req authorizeRequest
	_ = c.ShouldBindQuery(&req)     // string fields only: it cannot fail
	cl, err := req.check(h.clients) // again: this request stands on its own
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	if _, err := req.redirectWithCode(""); err != nil { // parse before storing anything
		_ = c.Error(err)
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid redirect URL"})
		return
	}

	code, hash := newSecret()
	if err := h.queries.CreateOAuthCode(c.Request.Context(), db.CreateOAuthCodeParams{
		CodeHash:      hash,
		ClientID:      cl.ID,
		UserID:        auth.CurrentUser(c).ID,
		RedirectUri:   req.RedirectURI,
		CodeChallenge: req.CodeChallenge,
	}); err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "approve failed"})
		return
	}
	redirect, _ := req.redirectWithCode(code) // parsed fine above
	c.JSON(http.StatusOK, gin.H{"redirect": redirect})
}

// token issues tokens: for a one-time code (authorization_code) or a refresh
// token (refresh_token). Clients post a form, not JSON.
// POST /oauth/token
func (h *handler) token(c *gin.Context) {
	c.Header("Cache-Control", "no-store") // tokens must never be cached
	switch c.PostForm("grant_type") {
	case "authorization_code":
		h.swapCode(c)
	case "refresh_token":
		h.refresh(c)
	case "":
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"}) // e.g. JSON instead of a form
	default:
		c.JSON(http.StatusBadRequest, gin.H{"error": "unsupported_grant_type"})
	}
}

// swapCode swaps a one-time code for an access and a refresh token.
func (h *handler) swapCode(c *gin.Context) {
	raw, verifier := c.PostForm("code"), c.PostForm("code_verifier")
	clientID, redirectURI := c.PostForm("client_id"), c.PostForm("redirect_uri")
	// Checked before the code is taken, so a malformed request does not use it up.
	if raw == "" || verifier == "" || clientID == "" || redirectURI == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	ctx := c.Request.Context()

	code, err := h.queries.TakeOAuthCode(ctx, hashSecret(raw))
	if errors.Is(err, pgx.ErrNoRows) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant"}) // unknown or already used
		return
	}
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	if !code.Live ||
		clientID != code.ClientID ||
		redirectURI != code.RedirectUri ||
		!pkceMatches(verifier, code.CodeChallenge) {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant"})
		return
	}

	access, accessHash := newSecret()
	refresh, refreshHash := newSecret()
	if err := h.queries.UpsertOAuthTokens(ctx, db.UpsertOAuthTokensParams{
		UserID:      code.UserID,
		ClientID:    code.ClientID,
		AccessHash:  accessHash,
		RefreshHash: refreshHash,
	}); err != nil {
		// The code is already gone: the user approves again.
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	writeTokens(c, access, refresh)
}

// refresh swaps a refresh token for a new pair (rotation). The old refresh
// token is remembered: if it is used again, all of the row's tokens are revoked.
func (h *handler) refresh(c *gin.Context) {
	raw, clientID := c.PostForm("refresh_token"), c.PostForm("client_id")
	if raw == "" || clientID == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_request"})
		return
	}
	ctx := c.Request.Context()

	access, accessHash := newSecret()
	refresh, refreshHash := newSecret()
	_, err := h.queries.RotateOAuthTokens(ctx, db.RotateOAuthTokensParams{
		NewRefreshHash: refreshHash,
		NewAccessHash:  accessHash,
		RefreshHash:    hashSecret(raw),
		ClientID:       clientID,
	})
	if errors.Is(err, pgx.ErrNoRows) {
		h.refreshRefused(c, raw)
		return
	}
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	writeTokens(c, access, refresh)
}

// refreshRefused answers a refresh token that is unknown, expired or for
// another client. One that was already replaced revokes the row.
func (h *handler) refreshRefused(c *gin.Context, raw string) {
	revoked, err := h.queries.DeleteOAuthTokensByPrevRefresh(c.Request.Context(), hashSecret(raw))
	if err != nil {
		// Not invalid_grant: the client would drop working tokens over an outage.
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "server_error"})
		return
	}
	if revoked > 0 {
		_ = c.Error(errors.New("oauth: replaced refresh token used again; tokens revoked"))
	}
	c.JSON(http.StatusBadRequest, gin.H{"error": "invalid_grant"})
}

// writeTokens answers a token request with a new pair.
func writeTokens(c *gin.Context, access, refresh string) {
	c.JSON(http.StatusOK, gin.H{
		"access_token":  access,
		"token_type":    "Bearer",
		"expires_in":    int(accessTTL.Seconds()),
		"refresh_token": refresh,
	})
}

// connectionResponse is one app connected to the user's account.
type connectionResponse struct {
	ClientID    string    `json:"client_id"`
	Name        string    `json:"name"`
	ConnectedAt time.Time `json:"connected_at"`
}

// connections lists the apps the user has connected.
// GET /api/v1/oauth/connections
func (h *handler) connections(c *gin.Context) {
	rows, err := h.queries.ListOAuthConnections(c.Request.Context(), auth.CurrentUser(c).ID)
	if err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to list connected apps"})
		return
	}
	out := make([]connectionResponse, 0, len(rows))
	for _, r := range rows {
		name := r.ClientID // a client since removed from the code still shows
		if cl, ok := clientByID(h.clients, r.ClientID); ok {
			name = cl.Name
		}
		out = append(out, connectionResponse{ClientID: r.ClientID, Name: name, ConnectedAt: r.CreatedAt})
	}
	c.JSON(http.StatusOK, out)
}

// disconnect deletes the user's tokens and pending codes for one app. An app
// that is not connected is fine too: the result is the same.
// DELETE /api/v1/oauth/connections/:client
func (h *handler) disconnect(c *gin.Context) {
	if err := h.queries.DeleteOAuthConnection(c.Request.Context(), db.DeleteOAuthConnectionParams{
		UserID:   auth.CurrentUser(c).ID,
		ClientID: c.Param("client"),
	}); err != nil {
		_ = c.Error(err)
		c.JSON(http.StatusInternalServerError, gin.H{"error": "failed to disconnect"})
		return
	}
	c.Status(http.StatusNoContent)
}
