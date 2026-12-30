// Package web holds the built client inside the program.
package web

import (
	"embed"
	"io/fs"
)

// The .gitkeep file in dist lets the server compile before the client is built.
//
//go:embed all:dist
var files embed.FS

// Files returns the built client, with index.html at the top.
func Files() fs.FS {
	dist, err := fs.Sub(files, "dist")
	if err != nil {
		panic(err) // the name is fixed above, so this cannot happen
	}
	return dist
}
