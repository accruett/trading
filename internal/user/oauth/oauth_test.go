package oauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

const testPublicURL = "https://trade.example.com"

func newTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterRoutes(router, testPublicURL)
	return router
}

// getJSON sends a GET to router and decodes the JSON answer.
func getJSON(t *testing.T, router http.Handler, path string) map[string]any {
	t.Helper()
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, path, nil))
	if rec.Code != http.StatusOK {
		t.Fatalf("GET %s: status %d, body %s", path, rec.Code, rec.Body)
	}
	var body map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	return body
}

func TestServerMetadata(t *testing.T) {
	body := getJSON(t, newTestRouter(), "/.well-known/oauth-authorization-server")

	for key, want := range map[string]string{
		"issuer":                 testPublicURL,
		"authorization_endpoint": testPublicURL + "/connect",
		"token_endpoint":         testPublicURL + "/oauth/token",
		"registration_endpoint":  testPublicURL + "/oauth/register",
	} {
		if body[key] != want {
			t.Errorf("%s = %v, want %s", key, body[key], want)
		}
	}
	// OAuth 2.1 forbids PKCE "plain"; only S256 may be offered.
	methods, _ := body["code_challenge_methods_supported"].([]any)
	if len(methods) != 1 || methods[0] != "S256" {
		t.Errorf("code_challenge_methods_supported = %v, want [S256]", methods)
	}
	if _, ok := body["jwks_uri"]; ok {
		t.Error("jwks_uri is set; we sign nothing")
	}
}

func TestResourceMetadata(t *testing.T) {
	body := getJSON(t, newTestRouter(), "/.well-known/oauth-protected-resource/api/v1/mcp")

	if got := body["resource"]; got != testPublicURL+"/api/v1/mcp" {
		t.Errorf("resource = %v", got)
	}
	servers, _ := body["authorization_servers"].([]any)
	if len(servers) != 1 || servers[0] != testPublicURL {
		t.Errorf("authorization_servers = %v, want [%s]", servers, testPublicURL)
	}
}
