package universe

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestBadInput: requests rejected before any query, so no database is needed.
func TestBadInput(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	RegisterRoutes(r.Group("/api/v1"), nil, "zerodha")

	tests := []struct{ method, path string }{
		{http.MethodGet, "/api/v1/market/instruments/search"},
		{http.MethodGet, "/api/v1/market/instruments/search?q=+R+"},
		{http.MethodPut, "/api/v1/market/universe/abc"},
		{http.MethodPut, "/api/v1/market/universe/0"},
		{http.MethodDelete, "/api/v1/market/universe/-4"},
	}
	for _, tt := range tests {
		t.Run(tt.method+" "+tt.path, func(t *testing.T) {
			w := httptest.NewRecorder()
			r.ServeHTTP(w, httptest.NewRequestWithContext(t.Context(), tt.method, tt.path, nil))
			if w.Code != http.StatusBadRequest {
				t.Errorf("status = %d, want 400 (body %s)", w.Code, w.Body)
			}
		})
	}
}

func TestEscapeLike(t *testing.T) {
	if got, want := escapeLike(`50%_\x`), `50\%\_\\x`; got != want {
		t.Errorf("escapeLike = %q, want %q", got, want)
	}
}
