// Package web holds the front end's production build, embedded so that the desktop app serves it from its own binary,
// as hypomnema's web/embed.go does (from Omnara's frontend/apps/web/embed.go and Coder's site/site_embed.go). dist/ is
// filled by `pnpm build`; without it only dist/.gitkeep is embedded and the app shows a placeholder page.
package web

import (
	"embed"
	"io/fs"
)

//go:embed all:dist
var dist embed.FS

// Dist is the build: index.html and assets/.
func Dist() fs.FS {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		panic(err) // dist is embedded above; fs.Sub fails only on an invalid name.
	}

	return sub
}
