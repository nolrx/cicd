package store

import (
	"context"
	"database/sql"
)

// GetSetting returns an app_settings value, or ErrNotFound.
func (s *Store) GetSetting(ctx context.Context, key string) (string, error) {
	var v string
	err := s.DB.QueryRowContext(ctx, `SELECT value FROM app_settings WHERE key=?`, key).Scan(&v)
	if err == sql.ErrNoRows {
		return "", ErrNotFound
	}
	return v, err
}

// SetSetting upserts an app_settings value.
func (s *Store) SetSetting(ctx context.Context, key, value string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO app_settings (key, value, updated_at) VALUES (?,?,?)
		ON CONFLICT(key) DO UPDATE SET value=excluded.value, updated_at=excluded.updated_at`,
		key, value, NowMillis())
	return err
}

const sessionCols = `id, role, user_id, token_hash, csrf_token, expires_at, created_at, updated_at`

func scanSession(sc interface{ Scan(...any) error }) (*Session, error) {
	var sess Session
	err := sc.Scan(&sess.ID, &sess.Role, &sess.UserID, &sess.TokenHash, &sess.CSRFToken,
		&sess.ExpiresAt, &sess.CreatedAt, &sess.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &sess, nil
}

// CreateUserSession creates an authenticated session bound to a user. The
// caller supplies the token hash and CSRF token (generated in the auth package).
func (s *Store) CreateUserSession(ctx context.Context, userID, role, tokenHash, csrfToken string, expiresAt Millis) (*Session, error) {
	sess := &Session{ID: NewID("sess"), Role: role, UserID: userID, TokenHash: tokenHash,
		CSRFToken: csrfToken, ExpiresAt: expiresAt, CreatedAt: NowMillis(), UpdatedAt: NowMillis()}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO sessions (id, role, user_id, token_hash, csrf_token, expires_at, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?)`,
		sess.ID, sess.Role, sess.UserID, sess.TokenHash, sess.CSRFToken, sess.ExpiresAt, sess.CreatedAt, sess.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return sess, nil
}

// GetSessionByTokenHash returns the unexpired session matching tokenHash, or
// ErrNotFound. Legacy rows (token_hash='') can never match because tokenHash is
// always a 64-char hex digest.
func (s *Store) GetSessionByTokenHash(ctx context.Context, tokenHash string) (*Session, error) {
	if tokenHash == "" {
		return nil, ErrNotFound
	}
	row := s.DB.QueryRowContext(ctx, `SELECT `+sessionCols+` FROM sessions
		WHERE token_hash=? AND expires_at > ?`, tokenHash, NowMillis())
	return scanSession(row)
}

// DeleteSession removes one session (logout).
func (s *Store) DeleteSession(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE id=?`, id)
	return err
}

// DeleteUserSessions removes all sessions for a user (password change /
// deactivation), forcing re-login everywhere.
func (s *Store) DeleteUserSessions(ctx context.Context, userID string) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE user_id=?`, userID)
	return err
}

// PurgeExpiredSessions deletes sessions past their expiry.
func (s *Store) PurgeExpiredSessions(ctx context.Context) error {
	_, err := s.DB.ExecContext(ctx, `DELETE FROM sessions WHERE expires_at > 0 AND expires_at <= ?`, NowMillis())
	return err
}

// SetSessionRole updates a session's role (kept in sync when an admin changes
// the user's role).
func (s *Store) SetSessionRole(ctx context.Context, id, role string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET role=?, updated_at=? WHERE id=?`, role, NowMillis(), id)
	return err
}

// SetUserSessionsRole updates the role on all live sessions of a user.
func (s *Store) SetUserSessionsRole(ctx context.Context, userID, role string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE sessions SET role=?, updated_at=? WHERE user_id=?`, role, NowMillis(), userID)
	return err
}
