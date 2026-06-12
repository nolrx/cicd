// Package auth provides password hashing, session token generation, and login
// rate limiting for the real authentication flow. Tokens are random 256-bit
// values handed to the cookie; only their SHA-256 hash is persisted, so a copied
// database cannot be replayed into a valid session.
package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"sync"
	"time"

	"golang.org/x/crypto/bcrypt"
)

const (
	// SessionTTL is the absolute session lifetime.
	SessionTTL = 7 * 24 * time.Hour
	bcryptCost = 12
)

// HashPassword returns the bcrypt hash of pw.
func HashPassword(pw string) (string, error) {
	b, err := bcrypt.GenerateFromPassword([]byte(pw), bcryptCost)
	return string(b), err
}

// VerifyPassword reports whether pw matches the stored bcrypt hash.
func VerifyPassword(hash, pw string) bool {
	return bcrypt.CompareHashAndPassword([]byte(hash), []byte(pw)) == nil
}

var (
	dummyOnce sync.Once
	dummyHash string
)

// VerifyDummy burns a real bcrypt comparison against a throwaway hash. Called
// when the username doesn't exist so login timing doesn't reveal which
// usernames are registered.
func VerifyDummy(pw string) {
	dummyOnce.Do(func() {
		h, err := HashPassword("dummy-timing-equalizer")
		if err == nil {
			dummyHash = h
		}
	})
	if dummyHash != "" {
		_ = bcrypt.CompareHashAndPassword([]byte(dummyHash), []byte(pw))
	}
}

// NewToken returns a fresh session token (sent to the client) and its SHA-256
// hex hash (the only form persisted).
func NewToken() (token, tokenHash string, err error) {
	var b [32]byte
	if _, err = rand.Read(b[:]); err != nil {
		return "", "", err
	}
	token = hex.EncodeToString(b[:])
	return token, HashToken(token), nil
}

// HashToken returns the persisted form of a session token.
func HashToken(token string) string {
	sum := sha256.Sum256([]byte(token))
	return hex.EncodeToString(sum[:])
}

// NewCSRFToken returns a random CSRF token (double-submit cookie pattern).
func NewCSRFToken() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// EqualToken constant-time-compares two token strings.
func EqualToken(a, b string) bool {
	return len(a) == len(b) && subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1
}

// RandomPassword returns a generated initial admin password.
func RandomPassword() (string, error) {
	var b [12]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", err
	}
	return hex.EncodeToString(b[:]), nil
}

// ---- login rate limiting ---------------------------------------------------

// LoginLimiter is an in-memory fixed-window limiter keyed by (ip, username),
// allowing at most `limit` failed attempts per window. Successful logins reset
// the key.
type LoginLimiter struct {
	mu     sync.Mutex
	limit  int
	window time.Duration
	hits   map[string][]time.Time
}

// NewLoginLimiter returns a limiter allowing limit failures per window.
func NewLoginLimiter(limit int, window time.Duration) *LoginLimiter {
	return &LoginLimiter{limit: limit, window: window, hits: make(map[string][]time.Time)}
}

// Allow reports whether another attempt for key is currently permitted.
func (l *LoginLimiter) Allow(key string) bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	now := time.Now()
	kept := l.hits[key][:0]
	for _, t := range l.hits[key] {
		if now.Sub(t) < l.window {
			kept = append(kept, t)
		}
	}
	l.hits[key] = kept
	return len(kept) < l.limit
}

// Fail records a failed attempt for key.
func (l *LoginLimiter) Fail(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.hits[key] = append(l.hits[key], time.Now())
}

// Reset clears the failure history for key (call on successful login).
func (l *LoginLimiter) Reset(key string) {
	l.mu.Lock()
	defer l.mu.Unlock()
	delete(l.hits, key)
}
