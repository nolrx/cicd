//go:build prod

package webembed

import (
	"embed"
	"io/fs"
)

// dist holds the built SPA, copied into this package by `make build` before a
// prod build (go build -tags prod).
//
//go:embed all:dist
var dist embed.FS

// FS returns the embedded SPA rooted at dist/.
func FS() (fs.FS, bool) {
	sub, err := fs.Sub(dist, "dist")
	if err != nil {
		return nil, false
	}
	return sub, true
}
