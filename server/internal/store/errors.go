package store

import "errors"

// ErrNotFound is returned by Get* methods when no row matches.
var ErrNotFound = errors.New("store: not found")

// ErrConflict is returned on unique-constraint violations (e.g. duplicate
// username).
var ErrConflict = errors.New("store: conflict")
