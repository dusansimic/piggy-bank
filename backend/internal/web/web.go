// Package web embeds the built frontend (Vite output). "mise run build" copies frontend/dist
// to internal/web/dist before the Go build. In a fresh checkout the directory holds only
// .gitkeep and the server answers a short text 404 instead of the SPA.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// FS returns the embedded frontend files (index.html at the root).
func FS() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // the dist directory is part of the embed pattern
	}
	return sub
}
