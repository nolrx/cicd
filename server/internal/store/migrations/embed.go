// Package migrations holds embedded forward-only SQL migration files.
package migrations

import "embed"

// FS contains every *.sql migration, applied in lexical order by version.
//
//go:embed *.sql
var FS embed.FS
