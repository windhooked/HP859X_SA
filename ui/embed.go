// Package ui holds the built browser interface. `make ui-build` fills build/.
package ui

import (
	"embed"
	"io/fs"
)

//go:embed all:build
var build embed.FS

// Files returns the interface's files.
func Files() fs.FS {
	f, err := fs.Sub(build, "build")
	if err != nil {
		panic(err) // the directory is embedded above
	}
	return f
}
