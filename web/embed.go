// Package web embeds the built React dashboard (PRD 32.11.3). The build (npm run build:web) writes
// it to web/dist; the binary serves it with no files on disk.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// UI is the built app, rooted at its index.html.
func UI() fs.FS {
	sub, _ := fs.Sub(dist, "dist")
	return sub
}
