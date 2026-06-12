package api

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/rbac"
	"igame.github.com/cicd/server/internal/store"
)

// listDeployConfigs returns the per-server deploy configs of a repo.
func (s *Server) listDeployConfigs(w http.ResponseWriter, r *http.Request) {
	cfgs, err := s.Store.ListDeployConfigs(r.Context(), chi.URLParam(r, "repoId"))
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, cfgs)
}

type deployConfigInput struct {
	ServerID       string `json:"serverId"`
	DeployPath     string `json:"deployPath"`
	RestartCommand string `json:"restartCommand"`
	HealthCheckURL string `json:"healthCheckUrl"`
	KeepReleases   int    `json:"keepReleases"`
}

// upsertDeployConfig creates or updates the deploy config for (repo, server).
func (s *Server) upsertDeployConfig(w http.ResponseWriter, r *http.Request) {
	repoID := chi.URLParam(r, "repoId")
	var in deployConfigInput
	if err := decodeJSON(r, &in); err != nil || in.ServerID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "serverId 必填")
		return
	}
	in.DeployPath = strings.TrimSpace(in.DeployPath)
	if in.DeployPath == "" || !strings.HasPrefix(in.DeployPath, "/") {
		writeError(w, http.StatusBadRequest, "bad_request", "deployPath 必须是绝对路径")
		return
	}
	if _, err := s.Store.GetRepo(r.Context(), repoID); handleStoreErr(w, err) {
		return
	}
	if _, err := s.Store.GetServer(r.Context(), in.ServerID); handleStoreErr(w, err) {
		return
	}
	cfg := &store.DeployConfig{
		RepoID:         repoID,
		ServerID:       in.ServerID,
		DeployPath:     in.DeployPath,
		RestartCommand: strings.TrimSpace(in.RestartCommand),
		HealthCheckURL: strings.TrimSpace(in.HealthCheckURL),
		KeepReleases:   in.KeepReleases,
	}
	if err := s.Store.UpsertDeployConfig(r.Context(), cfg); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.DeployConfigEdit, TargetType: "deploy_config",
		TargetID: cfg.ID, Meta: "repo=" + repoID + " server=" + in.ServerID + " path=" + in.DeployPath})
	writeJSON(w, http.StatusOK, cfg)
}
