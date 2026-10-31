// Package ui serves the Angular app embedded into the trader binary at build
// time. The Angular build output is copied into dist/ by `make web`.
package ui

import (
	"embed"
	"io/fs"
	"net/http"
	"path"
	"strings"
)

//go:embed all:dist
var embedded embed.FS

// Handler serves the embedded UI. built reports whether a UI build was
// embedded; without one every request gets a 503 explaining how to build it.
func Handler() (h http.Handler, built bool) {
	dist, err := fs.Sub(embedded, "dist")
	if err != nil {
		panic(err) // "dist" is a compile-time embed path; this cannot fail
	}
	return newHandler(dist)
}

func newHandler(dist fs.FS) (http.Handler, bool) {
	if _, err := fs.Stat(dist, "index.html"); err != nil {
		return http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
			http.Error(w, "UI not built: run `make web` and rebuild trader", http.StatusServiceUnavailable)
		}), false
	}

	files := http.FileServerFS(dist)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		name := strings.TrimPrefix(path.Clean(r.URL.Path), "/")
		if name == "" || !isFile(dist, name) {
			// app shell / client-side route: always revalidate so deploys show up immediately
			w.Header().Set("Cache-Control", "no-cache")
			http.ServeFileFS(w, r, dist, "index.html")
			return
		}
		if ext := path.Ext(name); ext == ".js" || ext == ".css" {
			// Angular emits content-hashed names for these, so they never change
			w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
		}
		files.ServeHTTP(w, r)
	}), true
}

func isFile(fsys fs.FS, name string) bool {
	info, err := fs.Stat(fsys, name)
	return err == nil && !info.IsDir()
}
