//go:build !prod

// Package webembed exposes the built SPA in prod builds and nothing in dev.
package webembed

import "io/fs"

// FS returns the embedded SPA filesystem. In dev builds there is none, so the Go
// server serves only the API and the SPA is served by Vite.
func FS() (fs.FS, bool) { return nil, false }
