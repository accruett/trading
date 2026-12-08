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
}

// RegisterRoutes adds the OAuth endpoints. They sit on the root router because
// clients look for /.well-known at the root of the domain.
func RegisterRoutes(router *gin.Engine, publicURL string) {
	h := &handler{publicURL: publicURL}
	router.GET("/.well-known/oauth-protected-resource"+mcpPath, h.resourceMetadata)
	router.GET("/.well-known/oauth-authorization-server", h.serverMetadata)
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
