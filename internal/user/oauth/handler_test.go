package oauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

const testPublicURL = "https://trade.example.com"

func newTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	RegisterRoutes(router, testPublicURL, true)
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

// postJSON sends body to router as JSON and returns the status and decoded answer.
func postJSON(t *testing.T, router http.Handler, path, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var out map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatalf("POST %s: %v (body %s)", path, err, rec.Body)
	}
	return rec.Code, out
}

func TestRegister(t *testing.T) {
	router := newTestRouter()

	cases := []struct {
		name, body, wantError, wantClient string
		wantCode                          int
	}{
		{"claude", `{"redirect_uris":["` + claudeRedirect + `"],"client_name":"Claude"}`, "", "claude", http.StatusCreated},
		{"claude.com callback", `{"redirect_uris":["https://claude.com/api/mcp/auth_callback"]}`, "", "claude", http.StatusCreated},
		{"unknown URL skipped", `{"redirect_uris":["https://claude.com/cb","` + claudeRedirect + `"]}`, "", "claude", http.StatusCreated},
		{"unknown redirect", `{"redirect_uris":["https://evil.example/cb"]}`, "invalid_redirect_uri", "", http.StatusBadRequest},
		{"no redirect", `{}`, "invalid_redirect_uri", "", http.StatusBadRequest},
		{"bad JSON", `{`, "invalid_client_metadata", "", http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			code, body := postJSON(t, router, "/oauth/register", tc.body)
			if code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body %v)", code, tc.wantCode, body)
			}
			if tc.wantError != "" {
				if body["error"] != tc.wantError {
					t.Errorf("error = %v, want %s", body["error"], tc.wantError)
				}
				return
			}
			if body["client_id"] != tc.wantClient {
				t.Errorf("client_id = %v, want %s", body["client_id"], tc.wantClient)
			}
			uris, _ := body["redirect_uris"].([]any)
			if !slices.Contains(uris, any(claudeRedirect)) {
				t.Errorf("redirect_uris = %v, want the known client's list", uris)
			}
			if body["token_endpoint_auth_method"] != "none" {
				t.Errorf("token_endpoint_auth_method = %v, want none", body["token_endpoint_auth_method"])
			}
		})
	}
}

// Browser clients (MCP Inspector) need CORS on every OAuth route, the
// preflight included; without a route the preflight would get the UI's HTML.
func TestCORS(t *testing.T) {
	router := newTestRouter()
	for _, path := range []string{
		"/.well-known/oauth-protected-resource/api/v1/mcp",
		"/.well-known/oauth-authorization-server",
		"/oauth/register",
	} {
		req := httptest.NewRequestWithContext(t.Context(), http.MethodOptions, path, nil)
		req.Header.Set("Origin", "http://localhost:6274")
		req.Header.Set("Access-Control-Request-Method", http.MethodPost)
		rec := httptest.NewRecorder()
		router.ServeHTTP(rec, req)
		if rec.Code != http.StatusNoContent {
			t.Errorf("OPTIONS %s: status %d, want 204", path, rec.Code)
		}
		if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
			t.Errorf("OPTIONS %s: Allow-Origin = %q, want *", path, got)
		}
	}

	// The real request carries the header too.
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/.well-known/oauth-authorization-server", nil))
	if got := rec.Header().Get("Access-Control-Allow-Origin"); got != "*" {
		t.Errorf("GET: Allow-Origin = %q, want *", got)
	}
}
