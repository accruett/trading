package logs

import (
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gin-gonic/gin"
)

// get calls GET /api/v1/system/logs?query on a router with only this
// feature's routes (no auth: RequireUser is tested in user/auth).
func get(t *testing.T, h *handler, query string) (int, string) {
	t.Helper()
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.GET("/api/v1/system/logs", h.list)

	w := httptest.NewRecorder()
	req := httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/api/v1/system/logs?"+query, nil)
	r.ServeHTTP(w, req)
	return w.Code, w.Body.String()
}

func TestListRejectsBadFilters(t *testing.T) {
	for query, want := range map[string]string{
		"limit=0":         `{"error":"limit must be a number from 1 to 1000"}`,
		"limit=1001":      `{"error":"limit must be a number from 1 to 1000"}`,
		"limit=ten":       `{"error":"limit must be a number from 1 to 1000"}`,
		"level=trace":     `{"error":"level must be debug, info, warn or error"}`,
		"before=10:15":    `{"error":"before must be an RFC 3339 time, e.g. 2026-11-28T10:15:00+05:30"}`,
		"before=tomorrow": `{"error":"before must be an RFC 3339 time, e.g. 2026-11-28T10:15:00+05:30"}`,
	} {
		// No queries: a bad filter must be refused before the database is used.
		code, body := get(t, &handler{}, query)
		if code != http.StatusBadRequest || body != want {
			t.Errorf("%s: %d %s, want 400 %s", query, code, body, want)
		}
	}
}

func TestParseFilters(t *testing.T) {
	gin.SetMode(gin.TestMode)
	c, _ := gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet,
		"/?service=marketd&level=WARN&q=+nats+&before=2026-11-28T10:15:00%2B05:30&limit=50", nil)

	p, msg := parseFilters(c)
	if msg != "" {
		t.Fatalf("parseFilters: %s", msg)
	}
	if p.Service == nil || *p.Service != "marketd" || p.Search == nil || *p.Search != "nats" ||
		p.Before == nil || p.Before.UTC().Format("15:04") != "04:45" || p.RowLimit != 50 ||
		len(p.Levels) != 2 || p.Levels[0] != "WARN" || p.Levels[1] != "ERROR" {
		t.Errorf("params = %+v", p)
	}

	c, _ = gin.CreateTestContext(httptest.NewRecorder()) // a new one: gin caches the query
	c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil)
	p, msg = parseFilters(c)
	if msg != "" || p.Service != nil || p.Search != nil || p.Before != nil || p.Levels != nil || p.RowLimit != 200 {
		t.Errorf("defaults = %+v, %q; want no filters and limit 200", p, msg)
	}

	c, _ = gin.CreateTestContext(httptest.NewRecorder())
	c.Request = httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/?level=&service=&q=&before=", nil)
	p, msg = parseFilters(c)
	if msg != "" || p.Service != nil || p.Search != nil || p.Before != nil || p.Levels != nil {
		t.Errorf("empty filters = %+v, %q; want no filters", p, msg)
	}
}
