// Package web embeds the modular frontend assets into the single Go binary.
package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed assets
var assetFiles embed.FS

// Handler returns an http.Handler serving the embedded dashboard UI.
// Local assets are served directly from memory with Cache-Control: no-cache so
// binary upgrades never serve stale stylesheets or scripts from browser cache.
func Handler() (http.Handler, error) {
	sub, err := fs.Sub(assetFiles, "assets")
	if err != nil {
		return nil, err
	}
	fsHandler := http.FileServer(http.FS(sub))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-cache")
		fsHandler.ServeHTTP(w, r)
	}), nil
}
