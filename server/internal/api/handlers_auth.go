package api

import (
	"net/http"
	"strings"
	"time"

	"github.com/go-chi/chi/v5"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/auth"
	"igame.github.com/cicd/server/internal/rbac"
	"igame.github.com/cicd/server/internal/reqctx"
	"igame.github.com/cicd/server/internal/store"
)

func meResponse(u *store.User) map[string]any {
	return map[string]any{
		"id":          u.ID,
		"username":    u.Username,
		"role":        u.Role,
		"permissions": rbac.Permissions(u.Role),
		"roles":       []string{rbac.Admin, rbac.Operator, rbac.Viewer},
	}
}

func (s *Server) setAuthCookies(w http.ResponseWriter, token, csrf string, maxAge int) {
	http.SetCookie(w, &http.Cookie{
		Name: sessionCookie, Value: token, Path: "/",
		HttpOnly: true, SameSite: http.SameSiteLaxMode, Secure: s.Cfg.Prod && s.Cfg.TLSEnabled(),
		MaxAge: maxAge,
	})
	// Deliberately NOT HttpOnly: the SPA reads it to echo X-CSRF-Token.
	http.SetCookie(w, &http.Cookie{
		Name: csrfCookie, Value: csrf, Path: "/",
		SameSite: http.SameSiteLaxMode, Secure: s.Cfg.Prod && s.Cfg.TLSEnabled(),
		MaxAge: maxAge,
	})
}

// POST /api/auth/login — verify credentials, mint a session, set cookies.
// Rate-limited per (ip, username); both success and failure are audited.
func (s *Server) handleLogin(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if err := decodeJSON(r, &body); err != nil || body.Username == "" || body.Password == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "用户名和密码必填")
		return
	}
	body.Username = strings.TrimSpace(strings.ToLower(body.Username))
	limitKey := reqctx.IP(ctx) + "|" + body.Username
	if !s.LoginLimiter.Allow(limitKey) {
		s.Audit.Write(ctx, audit.Params{Action: "auth.login", Outcome: audit.Blocked,
			TargetType: "user", TargetID: body.Username, Reason: "rate limited"})
		writeError(w, http.StatusTooManyRequests, "rate_limited", "尝试次数过多，请稍后再试")
		return
	}

	u, err := s.Store.GetUserByUsername(ctx, body.Username)
	if err != nil || !u.IsActive || !auth.VerifyPassword(u.PasswordHash, body.Password) {
		if err != nil {
			auth.VerifyDummy(body.Password) // equalize timing for unknown usernames
		}
		s.LoginLimiter.Fail(limitKey)
		s.Audit.Write(ctx, audit.Params{Action: "auth.login", Outcome: audit.Denied,
			TargetType: "user", TargetID: body.Username, Reason: "invalid credentials"})
		writeError(w, http.StatusUnauthorized, "invalid_credentials", "用户名或密码错误")
		return
	}

	token, tokenHash, err := auth.NewToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "无法生成会话")
		return
	}
	csrf, err := auth.NewCSRFToken()
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "无法生成会话")
		return
	}
	expires := store.Millis(time.Now().Add(auth.SessionTTL).UnixMilli())
	sess, err := s.Store.CreateUserSession(ctx, u.ID, u.Role, tokenHash, csrf, expires)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", "无法创建会话")
		return
	}
	s.LoginLimiter.Reset(limitKey)
	_ = s.Store.TouchUserLogin(ctx, u.ID)
	_ = s.Store.PurgeExpiredSessions(ctx)
	s.setAuthCookies(w, token, csrf, int(auth.SessionTTL/time.Second))

	actx := reqctx.WithUser(reqctx.WithSession(ctx, sess.ID), u.ID, u.Username)
	s.Audit.Write(reqctx.WithRole(actx, u.Role), audit.Params{Action: "auth.login",
		TargetType: "user", TargetID: u.ID})
	writeJSON(w, http.StatusOK, meResponse(u))
}

// POST /api/auth/logout — delete the session and clear cookies.
func (s *Server) handleLogout(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if sid := reqctx.Session(ctx); sid != "" {
		_ = s.Store.DeleteSession(ctx, sid)
		s.Audit.Write(ctx, audit.Params{Action: "auth.logout", TargetType: "user", TargetID: reqctx.UserID(ctx)})
	}
	s.setAuthCookies(w, "", "", -1)
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// GET /api/auth/me — current identity + capabilities. 401 when unauthenticated
// (the SPA uses this to decide whether to show the login page). Under DevAuth it
// synthesizes an identity from the resolved role.
func (s *Server) handleMe(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	if s.Cfg.DevAuth && reqctx.UserID(ctx) == "dev" {
		role := reqctx.Role(ctx)
		writeJSON(w, http.StatusOK, map[string]any{
			"id": "dev", "username": "dev:" + role, "role": role,
			"permissions": rbac.Permissions(role),
			"roles":       []string{rbac.Admin, rbac.Operator, rbac.Viewer},
		})
		return
	}
	u, err := s.Store.GetUser(ctx, reqctx.UserID(ctx))
	if err != nil {
		writeError(w, http.StatusUnauthorized, "unauthorized", "请先登录")
		return
	}
	writeJSON(w, http.StatusOK, meResponse(u))
}

// POST /api/auth/password — change own password; revokes all other sessions.
func (s *Server) handleChangePassword(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		OldPassword string `json:"oldPassword"`
		NewPassword string `json:"newPassword"`
	}
	if err := decodeJSON(r, &body); err != nil || len(body.NewPassword) < 8 {
		writeError(w, http.StatusBadRequest, "bad_request", "新密码至少 8 位")
		return
	}
	u, err := s.Store.GetUser(ctx, reqctx.UserID(ctx))
	if handleStoreErr(w, err) {
		return
	}
	if !auth.VerifyPassword(u.PasswordHash, body.OldPassword) {
		s.Audit.Write(ctx, audit.Params{Action: "auth.password", Outcome: audit.Denied,
			TargetType: "user", TargetID: u.ID, Reason: "wrong old password"})
		writeError(w, http.StatusForbidden, "forbidden", "原密码错误")
		return
	}
	hash, err := auth.HashPassword(body.NewPassword)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	if err := s.Store.SetUserPassword(ctx, u.ID, hash); handleStoreErr(w, err) {
		return
	}
	_ = s.Store.DeleteUserSessions(ctx, u.ID) // force re-login everywhere
	s.setAuthCookies(w, "", "", -1)
	s.Audit.Write(ctx, audit.Params{Action: "auth.password", TargetType: "user", TargetID: u.ID})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// ---- user management (admin only) -----------------------------------------

func (s *Server) listUsers(w http.ResponseWriter, r *http.Request) {
	users, err := s.Store.ListUsers(r.Context())
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, users)
}

func (s *Server) createUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	var body struct {
		Username string `json:"username"`
		Password string `json:"password"`
		Role     string `json:"role"`
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "无效的请求体")
		return
	}
	body.Username = strings.TrimSpace(strings.ToLower(body.Username))
	if body.Username == "" || len(body.Password) < 8 {
		writeError(w, http.StatusBadRequest, "bad_request", "用户名必填，密码至少 8 位")
		return
	}
	if !rbac.ValidRole(body.Role) {
		writeError(w, http.StatusBadRequest, "bad_request", "未知角色: "+body.Role)
		return
	}
	hash, err := auth.HashPassword(body.Password)
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	u := &store.User{Username: body.Username, PasswordHash: hash, Role: body.Role, IsActive: true}
	if err := s.Store.CreateUser(ctx, u); err == store.ErrConflict {
		writeError(w, http.StatusConflict, "conflict", "用户名已存在")
		return
	} else if handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(ctx, audit.Params{Action: rbac.UserManage, TargetType: "user", TargetID: u.ID,
		Reason: "create user " + u.Username, After: u.Role})
	writeJSON(w, http.StatusCreated, u)
}

func (s *Server) updateUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	var body struct {
		Role     string `json:"role"`
		IsActive bool   `json:"isActive"`
		Password string `json:"password"` // optional admin reset
	}
	if err := decodeJSON(r, &body); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "无效的请求体")
		return
	}
	if !rbac.ValidRole(body.Role) {
		writeError(w, http.StatusBadRequest, "bad_request", "未知角色: "+body.Role)
		return
	}
	u, err := s.Store.GetUser(ctx, id)
	if handleStoreErr(w, err) {
		return
	}
	// Never lock out the last active admin.
	if u.Role == rbac.Admin && (body.Role != rbac.Admin || !body.IsActive) {
		if n, _ := s.Store.CountActiveAdmins(ctx); n <= 1 {
			writeError(w, http.StatusConflict, "conflict", "不能停用或降级最后一名管理员")
			return
		}
	}
	if err := s.Store.UpdateUser(ctx, id, body.Role, body.IsActive); handleStoreErr(w, err) {
		return
	}
	if body.Password != "" {
		if len(body.Password) < 8 {
			writeError(w, http.StatusBadRequest, "bad_request", "密码至少 8 位")
			return
		}
		hash, err := auth.HashPassword(body.Password)
		if err != nil {
			writeError(w, http.StatusInternalServerError, "internal", err.Error())
			return
		}
		if err := s.Store.SetUserPassword(ctx, id, hash); handleStoreErr(w, err) {
			return
		}
		_ = s.Store.DeleteUserSessions(ctx, id)
	} else if !body.IsActive {
		_ = s.Store.DeleteUserSessions(ctx, id)
	} else {
		_ = s.Store.SetUserSessionsRole(ctx, id, body.Role)
	}
	s.Audit.Write(ctx, audit.Params{Action: rbac.UserManage, TargetType: "user", TargetID: id,
		Reason: "update user " + u.Username, Before: u.Role, After: body.Role})
	out, _ := s.Store.GetUser(ctx, id)
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) deleteUser(w http.ResponseWriter, r *http.Request) {
	ctx := r.Context()
	id := chi.URLParam(r, "id")
	if id == reqctx.UserID(ctx) {
		writeError(w, http.StatusConflict, "conflict", "不能删除当前登录的账号")
		return
	}
	u, err := s.Store.GetUser(ctx, id)
	if handleStoreErr(w, err) {
		return
	}
	if u.Role == rbac.Admin {
		if n, _ := s.Store.CountActiveAdmins(ctx); n <= 1 {
			writeError(w, http.StatusConflict, "conflict", "不能删除最后一名管理员")
			return
		}
	}
	if err := s.Store.DeleteUser(ctx, id); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(ctx, audit.Params{Action: rbac.UserManage, TargetType: "user", TargetID: id,
		Reason: "delete user " + u.Username})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}
