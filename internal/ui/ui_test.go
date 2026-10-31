package ui

import (
	"net/http"
	"net/http/httptest"
	"testing"
	"testing/fstest"
)

func TestHandlerServesFilesAndSPAFallback(t *testing.T) {
	h, built := newHandler(fstest.MapFS{
		"index.html":  {Data: []byte("<app-root></app-root>")},
		"main-ABC.js": {Data: []byte("console.log(1)")},
	})
	if !built {
		t.Fatal("built = false, want true")
	}

	cases := []struct{ path, body, cache string }{
		{"/", "<app-root></app-root>", "no-cache"},
		{"/orders/123", "<app-root></app-root>", "no-cache"}, // client-side route
		{"/main-ABC.js", "console.log(1)", "public, max-age=31536000, immutable"},
	}
	for _, tc := range cases {
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, tc.path, nil))
		if rec.Code != http.StatusOK || rec.Body.String() != tc.body {
			t.Errorf("%s: got %d %q", tc.path, rec.Code, rec.Body.String())
		}
		if got := rec.Header().Get("Cache-Control"); got != tc.cache {
			t.Errorf("%s: Cache-Control = %q, want %q", tc.path, got, tc.cache)
		}
	}
}

func TestHandlerNotBuilt(t *testing.T) {
	h, built := newHandler(fstest.MapFS{".gitkeep": {}})
	if built {
		t.Fatal("built = true, want false")
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, httptest.NewRequestWithContext(t.Context(), http.MethodGet, "/", nil))
	if rec.Code != http.StatusServiceUnavailable {
		t.Fatalf("code = %d, want 503", rec.Code)
	}
}
