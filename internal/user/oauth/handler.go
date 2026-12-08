// Package oauth lets known apps (Claude) call the MCP endpoint for a user who
// approved them: OAuth 2.1 on top of the app login.
package oauth

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// mcpPath is the only endpoint the tokens work on.
const mcpPath = "/api/v1/mcp"

// handler holds what the OAuth endpoints need; each method is one endpoint.
type handler struct {
	publicURL string
	clients   []client
}

// RegisterRoutes adds the OAuth endpoints. They sit on the root router because
// clients look for /.well-known at the root of the domain.
func RegisterRoutes(router *gin.Engine, publicURL string, prod bool) {
	h := &handler{publicURL: publicURL, clients: knownClients(prod)}
	g := router.Group("", allowAnyOrigin)
	routes := []struct {
		method, path string
		handle       gin.HandlerFunc
	}{
		{http.MethodGet, "/.well-known/oauth-protected-resource" + mcpPath, h.resourceMetadata},
		{http.MethodGet, "/.well-known/oauth-authorization-server", h.serverMetadata},
		{http.MethodPost, "/oauth/register", h.register},
	}
	for _, rt := range routes {
		g.Handle(rt.method, rt.path, rt.handle)
		g.OPTIONS(rt.path) // the preflight; allowAnyOrigin answers it
	}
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
