package api

import (
	"net/http"
	"strconv"

	"igame.github.com/cicd/server/internal/store"
)

func queryInt(r *http.Request, key string, def int) int {
	if v, err := strconv.Atoi(r.URL.Query().Get(key)); err == nil {
		return v
	}
	return def
}

func queryInt64(r *http.Request, key string) int64 {
	v, _ := strconv.ParseInt(r.URL.Query().Get(key), 10, 64)
	return v
}

func (s *Server) appLogs(w http.ResponseWriter, r *http.Request) {
	f := store.LogFilter{
		Level:   r.URL.Query().Get("level"),
		Search:  r.URL.Query().Get("search"),
		SinceID: queryInt64(r, "sinceId"),
		Limit:   queryInt(r, "limit", 200),
	}
	logs, err := s.Store.ListAppLogs(r.Context(), f)
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) deployLogs(w http.ResponseWriter, r *http.Request) {
	f := store.LogFilter{
		Search:  r.URL.Query().Get("search"),
		RepoID:  r.URL.Query().Get("repoId"),
		Level:   r.URL.Query().Get("level"),
		SinceID: queryInt64(r, "sinceId"),
		Limit:   queryInt(r, "limit", 200),
	}
	logs, err := s.Store.ListDeployLogs(r.Context(), f)
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) auditLogs(w http.ResponseWriter, r *http.Request) {
	f := store.AuditFilter{
		Action:  r.URL.Query().Get("action"),
		Outcome: r.URL.Query().Get("outcome"),
		Search:  r.URL.Query().Get("search"),
		SinceID: queryInt64(r, "sinceId"),
		Limit:   queryInt(r, "limit", 200),
	}
	logs, err := s.Store.ListAudit(r.Context(), f)
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, logs)
}

func (s *Server) dashboardSummary(w http.ResponseWriter, r *http.Request) {
	sum, err := s.Store.DashboardSummary(r.Context())
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, sum)
}
