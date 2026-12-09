// Package web embeds the modular frontend assets into the single Go binary.
package web

import (
	"embed"
	"io/fs"
	"net/http"
)

//go:embed assets/*
var assetFiles embed.FS

// Handler returns an http.Handler serving the embedded dashboard UI.
func Handler() (http.Handler, error) {
	sub, err := fs.Sub(assetFiles, "assets")
	if err != nil {
		return nil, err
	}
	return http.FileServer(http.FS(sub)), nil
}
