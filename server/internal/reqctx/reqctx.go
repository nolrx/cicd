// Package reqctx carries per-request identity (role, session, request id, ip)
// through context.Context. The role middleware sets these; handlers and the audit
// logger read them. Kept in its own package so both sides can import it without a
// cycle.
package reqctx

import "context"

type ctxKey int

const (
	roleKey ctxKey = iota
	sessionKey
	requestIDKey
	ipKey
	userIDKey
	usernameKey
)

// WithUser returns ctx carrying the authenticated user's id and username.
func WithUser(ctx context.Context, id, username string) context.Context {
	ctx = context.WithValue(ctx, userIDKey, id)
	return context.WithValue(ctx, usernameKey, username)
}

// UserID returns the authenticated user id, or "".
func UserID(ctx context.Context) string {
	v, _ := ctx.Value(userIDKey).(string)
	return v
}

// Username returns the authenticated username, or "".
func Username(ctx context.Context) string {
	v, _ := ctx.Value(usernameKey).(string)
	return v
}

// Authenticated reports whether the request carries a logged-in user.
func Authenticated(ctx context.Context) bool { return UserID(ctx) != "" }

// WithRole returns ctx carrying the active role.
func WithRole(ctx context.Context, role string) context.Context {
	return context.WithValue(ctx, roleKey, role)
}

// Role returns the active role, or "viewer" if unset.
func Role(ctx context.Context) string {
	if v, ok := ctx.Value(roleKey).(string); ok && v != "" {
		return v
	}
	return "viewer"
}

// WithSession returns ctx carrying the session id.
func WithSession(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, sessionKey, id)
}

// Session returns the session id, or "".
func Session(ctx context.Context) string {
	v, _ := ctx.Value(sessionKey).(string)
	return v
}

// WithRequestID returns ctx carrying the request id.
func WithRequestID(ctx context.Context, id string) context.Context {
	return context.WithValue(ctx, requestIDKey, id)
}

// RequestID returns the request id, or "".
func RequestID(ctx context.Context) string {
	v, _ := ctx.Value(requestIDKey).(string)
	return v
}

// WithIP returns ctx carrying the client ip.
func WithIP(ctx context.Context, ip string) context.Context {
	return context.WithValue(ctx, ipKey, ip)
}

// IP returns the client ip, or "".
func IP(ctx context.Context) string {
	v, _ := ctx.Value(ipKey).(string)
	return v
}
