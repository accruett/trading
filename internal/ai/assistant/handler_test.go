package assistant

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

// TestAskRejectsBadBody checks the 400s, which answer before the Assistant
// or the logged-in user is needed.
func TestAskRejectsBadBody(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.POST("/api/v1/ai/ask", (&handler{}).ask)

	for body, want := range map[string]string{
		`not json`:            `{"error":"invalid JSON body"}`,
		`{}`:                  `{"error":"question is required"}`,
		`{"question":"  \n"}`: `{"error":"question is required"}`,
	} {
		w := httptest.NewRecorder()
		req := httptest.NewRequestWithContext(t.Context(), http.MethodPost, "/api/v1/ai/ask", strings.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		r.ServeHTTP(w, req)
		if w.Code != http.StatusBadRequest || w.Body.String() != want {
			t.Errorf("%s: %d %s, want 400 %s", body, w.Code, w.Body.String(), want)
		}
	}
}
