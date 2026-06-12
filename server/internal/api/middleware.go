package api

import (
	"net"
	"net/http"
	"strings"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/auth"
	"igame.github.com/cicd/server/internal/rbac"
	"igame.github.com/cicd/server/internal/reqctx"
	"igame.github.com/cicd/server/internal/store"
)

const (
	sessionCookie = "cicd_session"
	csrfCookie    = "cicd_csrf"
	csrfHeader    = "X-CSRF-Token"
)

// requestContext attaches request id, client ip, and the authenticated identity
// to the context. Identity comes from the session cookie (token hash lookup).
// With Cfg.DevAuth enabled (dev/test only) a bare X-Role header is trusted
// instead, preserving the original simulated-auth behavior.
func (s *Server) requestContext(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		ctx := r.Context()

		reqID := r.Header.Get("X-Request-Id")
		if reqID == "" {
			reqID = store.NewID("req")
		}
		w.Header().Set("X-Request-Id", reqID)
		ctx = reqctx.WithRequestID(ctx, reqID)
		ctx = reqctx.WithIP(ctx, clientIP(r))

		role := ""
		if s.Cfg.DevAuth {
			if h := r.Header.Get("X-Role"); h != "" && rbac.ValidRole(h) {
				role = h
				ctx = reqctx.WithUser(ctx, "dev", "dev:"+h)
			} else if q := r.URL.Query().Get("role"); q != "" && rbac.ValidRole(q) {
				// WS handshakes can't set headers from the browser.
				role = q
				ctx = reqctx.WithUser(ctx, "dev", "dev:"+q)
			}
		}
		if role == "" {
			if c, err := r.Cookie(sessionCookie); err == nil && c.Value != "" {
				if sess, err := s.Store.GetSessionByTokenHash(ctx, auth.HashToken(c.Value)); err == nil {
					if u, err := s.Store.GetUser(ctx, sess.UserID); err == nil && u.IsActive {
						role = u.Role
						ctx = reqctx.WithSession(ctx, sess.ID)
						ctx = reqctx.WithUser(ctx, u.ID, u.Username)
					}
				}
			}
		}
		if role == "" {
			role = rbac.Viewer // unauthenticated; requireAuth rejects API access
		}
		ctx = reqctx.WithRole(ctx, role)

		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

// requireAuth rejects unauthenticated API requests (401) and enforces CSRF on
// mutating requests via the double-submit cookie pattern: the value of the
// non-HttpOnly csrf cookie must be echoed in the X-CSRF-Token header. DevAuth
// bypasses both (tests drive the API headerlessly).
func (s *Server) requireAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if s.Cfg.DevAuth {
			next.ServeHTTP(w, r)
			return
		}
		if !reqctx.Authenticated(r.Context()) {
			writeError(w, http.StatusUnauthorized, "unauthorized", "请先登录")
			return
		}
		switch r.Method {
		case http.MethodGet, http.MethodHead, http.MethodOptions:
		default:
			c, err := r.Cookie(csrfCookie)
			if err != nil || c.Value == "" || !auth.EqualToken(c.Value, r.Header.Get(csrfHeader)) {
				s.Audit.Write(r.Context(), audit.Params{
					Action: "auth.csrf", Outcome: audit.Blocked, Reason: "CSRF token mismatch",
				})
				writeError(w, http.StatusForbidden, "csrf", "CSRF 校验失败，请刷新页面后重试")
				return
			}
		}
		next.ServeHTTP(w, r)
	})
}

// requireWSAuth guards WebSocket endpoints: the cookie session flows through the
// handshake, so authentication (or DevAuth) is still required, but CSRF does not
// apply to GET upgrades.
func (s *Server) requireWSAuth(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !s.Cfg.DevAuth && !reqctx.Authenticated(r.Context()) {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// requireRole wraps a handler with an RBAC check; on denial it audits and returns
// 403. Enforced server-side regardless of any client-side UX gating.
func (s *Server) requireRole(action string, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		role := reqctx.Role(r.Context())
		if !rbac.Can(role, action) {
			s.Audit.Write(r.Context(), audit.Params{
				Action:  action,
				Outcome: audit.Denied,
				Reason:  "role " + role + " is not permitted",
			})
			writeError(w, http.StatusForbidden, "forbidden", "当前角色（"+role+"）无权执行该操作")
			return
		}
		next(w, r)
	}
}

func clientIP(r *http.Request) string {
	if xff := r.Header.Get("X-Forwarded-For"); xff != "" {
		if i := strings.IndexByte(xff, ','); i >= 0 {
			return strings.TrimSpace(xff[:i])
		}
		return strings.TrimSpace(xff)
	}
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return r.RemoteAddr
	}
	return host
}
