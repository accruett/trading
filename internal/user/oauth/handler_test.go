package oauth

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

const testPublicURL = "https://trade.example.com"

func newTestRouter() *gin.Engine {
	gin.SetMode(gin.TestMode)
	router := gin.New()
	// The real authed group checks the session; consent does not read the user yet.
	RegisterRoutes(router, router.Group("/api/v1"), nil, testPublicURL, true)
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

func TestConsent(t *testing.T) {
	router := newTestRouter()
	valid := url.Values{
		"response_type":         {"code"},
		"client_id":             {"claude"},
		"redirect_uri":          {claudeRedirect},
		"code_challenge_method": {"S256"},
		"code_challenge":        {"nw4Cig7sk_DT0QSX9Qn-3UKs33fmbbp8bRuv1b5-wXw"},
		"state":                 {"x"},
	}
	with := func(key, value string) url.Values {
		q := url.Values{}
		for k, v := range valid {
			q[k] = v
		}
		if value == "" {
			q.Del(key)
		} else {
			q.Set(key, value)
		}
		return q
	}

	cases := []struct {
		name      string
		query     url.Values
		wantCode  int
		wantField string // client_name or error
	}{
		{"valid", valid, http.StatusOK, "Claude"},
		{"unknown client", with("client_id", "evil"), http.StatusBadRequest, "unknown app"},
		{"other client's redirect", with("redirect_uri", "http://localhost:6274/oauth/callback"), http.StatusBadRequest, "redirect URL does not belong to this app"},
		{"redirect near miss", with("redirect_uri", claudeRedirect+"/"), http.StatusBadRequest, "redirect URL does not belong to this app"},
		{"token response type", with("response_type", "token"), http.StatusBadRequest, "response_type must be code"},
		{"plain PKCE", with("code_challenge_method", "plain"), http.StatusBadRequest, "PKCE with S256 is required"},
		{"no challenge", with("code_challenge", ""), http.StatusBadRequest, "PKCE with S256 is required"},
		{"short challenge", with("code_challenge", "abc"), http.StatusBadRequest, "PKCE with S256 is required"},
		{"standard base64 challenge", with("code_challenge", "nw4Cig7sk_DT0QSX9Qn+3UKs33fmbbp8bRuv1b5-wXw"), http.StatusBadRequest, "PKCE with S256 is required"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet,
				"/api/v1/oauth/consent?"+tc.query.Encode(), nil))
			if rec.Code != tc.wantCode {
				t.Fatalf("status = %d, want %d (body %s)", rec.Code, tc.wantCode, rec.Body)
			}
			var body map[string]string
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			got := body["client_name"]
			if tc.wantCode != http.StatusOK {
				got = body["error"]
			}
			if got != tc.wantField {
				t.Errorf("got %q, want %q", got, tc.wantField)
			}
		})
	}
}

// A body /oauth/token cannot read (JSON, any missing field) is
// invalid_request, answered before the code is taken (so it is not used up).
// No database needed: the router's queries are nil and never reached.
func TestTokenInvalidRequest(t *testing.T) {
	router := newTestRouter()
	const full = "grant_type=authorization_code&code=c&code_verifier=v&client_id=claude&redirect_uri=" + claudeRedirect
	without := func(field string) string {
		v, _ := url.ParseQuery(full)
		v.Del(field)
		return v.Encode()
	}
	cases := map[string]struct{ contentType, body string }{
		"JSON body": {"application/json", `{"grant_type":"authorization_code","code":"c","code_verifier":"v"}`},
	}
	for _, field := range []string{"grant_type", "code", "code_verifier", "client_id", "redirect_uri"} {
		cases["no "+field] = struct{ contentType, body string }{"application/x-www-form-urlencoded", without(field)}
	}
	form := "application/x-www-form-urlencoded"
	cases["refresh: no refresh_token"] = struct{ contentType, body string }{form, "grant_type=refresh_token&client_id=claude"}
	cases["refresh: no client_id"] = struct{ contentType, body string }{form, "grant_type=refresh_token&refresh_token=r"}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) { checkInvalidRequest(t, router, tc.contentType, tc.body) })
	}
}

func checkInvalidRequest(t *testing.T, router http.Handler, contentType, body string) {
	t.Helper()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/oauth/token", strings.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	rec := httptest.NewRecorder()
	router.ServeHTTP(rec, req)
	var got map[string]string
	_ = json.Unmarshal(rec.Body.Bytes(), &got)
	if rec.Code != http.StatusBadRequest || got["error"] != "invalid_request" {
		t.Errorf("%d %v, want 400 invalid_request", rec.Code, got)
	}
}
