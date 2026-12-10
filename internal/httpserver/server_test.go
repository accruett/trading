package httpserver

import (
	"context"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gin-gonic/gin"
)

func newTestRouter(ui http.Handler, checks ...Check) http.Handler {
	return New(slog.New(slog.NewTextHandler(io.Discard, nil)), true, ui, checks...)
}

func request(h http.Handler, method, path string) *httptest.ResponseRecorder {
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(context.Background(), method, path, nil))
	return rec
}

func TestUnmatchedRoutes(t *testing.T) {
	ui := http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) { _, _ = w.Write([]byte("app")) })
	router := newTestRouter(ui)

	cases := []struct {
		method, path string
		code         int
		body         string
	}{
		{http.MethodGet, "/orders/1", http.StatusOK, "app"},                            // client-side route → UI
		{http.MethodGet, "/api/v1/nope", http.StatusNotFound, `{"error":"not found"}`}, // API never falls back to UI
		{http.MethodPost, "/orders", http.StatusNotFound, `{"error":"not found"}`},     // only GET/HEAD reach the UI
	}
	for _, tc := range cases {
		rec := request(router, tc.method, tc.path)
		if rec.Code != tc.code || rec.Body.String() != tc.body {
			t.Errorf("%s %s = %d %q, want %d %q", tc.method, tc.path, rec.Code, rec.Body.String(), tc.code, tc.body)
		}
	}

	if rec := request(newTestRouter(nil), http.MethodGet, "/"); rec.Code != http.StatusNotFound {
		t.Errorf("no UI: GET / = %d, want 404", rec.Code)
	}
}

func TestReadyz(t *testing.T) {
	ok := Check{Name: "a", Fn: func(context.Context) error { return nil }}
	down := Check{Name: "b", Fn: func(context.Context) error { return errors.New("down") }}

	if rec := request(newTestRouter(nil, ok), http.MethodGet, "/readyz"); rec.Code != http.StatusOK {
		t.Errorf("all ok: code = %d, want 200", rec.Code)
	}
	rec := request(newTestRouter(nil, ok, down), http.MethodGet, "/readyz")
	want := `{"checks":{"a":"ok","b":"down"},"status":"unavailable"}`
	if rec.Code != http.StatusServiceUnavailable || rec.Body.String() != want {
		t.Errorf("one down: got %d %s, want 503 %s", rec.Code, rec.Body.String(), want)
	}
}

func TestRunFailsWhenPortInUse(t *testing.T) {
	var lc net.ListenConfig
	ln, err := lc.Listen(context.Background(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer ln.Close()

	if err := Run(context.Background(), ln.Addr().String(), http.NotFoundHandler()); err == nil {
		t.Fatal("Run returned nil, want a listen error")
	}
}

func TestRunStopsWhenContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- Run(ctx, "127.0.0.1:0", http.NotFoundHandler()) }()

	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Run = %v, want nil after graceful shutdown", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Run did not return after cancel")
	}
}

func TestBodyLimit(t *testing.T) {
	router := New(slog.New(slog.NewTextHandler(io.Discard, nil)), true, nil)
	router.POST("/echo", func(c *gin.Context) {
		b, err := io.ReadAll(c.Request.Body)
		var tooBig *http.MaxBytesError
		if errors.As(err, &tooBig) {
			c.Status(http.StatusRequestEntityTooLarge)
			return
		}
		c.String(http.StatusOK, "%d", len(b))
	})

	for _, tc := range []struct {
		name string
		size int
		code int
	}{
		{"at limit", maxBodyBytes, http.StatusOK},
		{"over limit", maxBodyBytes + 1, http.StatusRequestEntityTooLarge},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(context.Background(), http.MethodPost, "/echo",
				strings.NewReader(strings.Repeat("x", tc.size)))
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if rec.Code != tc.code {
				t.Errorf("status = %d, want %d", rec.Code, tc.code)
			}
		})
	}
}

func TestClientIP(t *testing.T) {
	router := New(slog.New(slog.NewTextHandler(io.Discard, nil)), true, nil)
	router.GET("/ip", func(c *gin.Context) { c.String(http.StatusOK, c.ClientIP()) })

	for _, tc := range []struct {
		name    string
		remote  string
		headers map[string]string
		want    string
	}{
		{"direct, no proxy", "203.0.113.9:4000", nil, "203.0.113.9"},
		{"via Caddy on loopback", "127.0.0.1:4000", map[string]string{"X-Forwarded-For": "203.0.113.9"}, "203.0.113.9"},
		{"via Caddy on IPv6 loopback", "[::1]:4000", map[string]string{"X-Forwarded-For": "203.0.113.9"}, "203.0.113.9"},
		{"forwarded header from a non-proxy is ignored", "203.0.113.9:4000", map[string]string{"X-Forwarded-For": "198.51.100.1"}, "203.0.113.9"},
		{"X-Real-IP is never trusted", "127.0.0.1:4000", map[string]string{"X-Real-IP": "198.51.100.1"}, "127.0.0.1"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			req := httptest.NewRequestWithContext(context.Background(), http.MethodGet, "/ip", nil)
			req.RemoteAddr = tc.remote
			for k, v := range tc.headers {
				req.Header.Set(k, v)
			}
			rec := httptest.NewRecorder()
			router.ServeHTTP(rec, req)
			if got := rec.Body.String(); got != tc.want {
				t.Errorf("ClientIP = %q, want %q", got, tc.want)
			}
		})
	}
}
