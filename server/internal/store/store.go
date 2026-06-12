package store

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/base32"
	"fmt"

	"igame.github.com/cicd/server/internal/secret"
)

// Store is the data-access aggregate over a single SQLite database. All methods
// are context-aware; writes that touch multiple rows go through withTx.
type Store struct {
	DB *sql.DB

	// cipher, when set, transparently encrypts/decrypts secrets at rest
	// (ssh private keys, config-version contents). See crypto.go.
	cipher *secret.Cipher
}

// Close closes the underlying database.
func (s *Store) Close() error { return s.DB.Close() }

// Migrate applies all embedded forward-only migrations idempotently.
func (s *Store) Migrate() error { return runMigrations(s.DB) }

// withTx runs fn inside a transaction, committing on success and rolling back on
// error or panic.
func (s *Store) withTx(ctx context.Context, fn func(*sql.Tx) error) (err error) {
	tx, err := s.DB.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer func() {
		if p := recover(); p != nil {
			_ = tx.Rollback()
			panic(p)
		}
		if err != nil {
			_ = tx.Rollback()
		}
	}()
	if err = fn(tx); err != nil {
		return err
	}
	return tx.Commit()
}

var idEncoding = base32.NewEncoding("0123456789abcdefghjkmnpqrstvwxyz").WithPadding(base32.NoPadding)

// NewID returns a short, opaque, prefixed identifier (e.g. "srv_3f9k...").
func NewID(prefix string) string {
	var b [10]byte
	if _, err := rand.Read(b[:]); err != nil {
		// rand.Read essentially never fails; fall back to a zeroed id rather than panic.
		return prefix + "_0000000000000000"
	}
	return fmt.Sprintf("%s_%s", prefix, idEncoding.EncodeToString(b[:]))
}
