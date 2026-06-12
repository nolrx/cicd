package api

import (
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/rbac"
	"igame.github.com/cicd/server/internal/reqctx"
	"igame.github.com/cicd/server/internal/store"
)

func (s *Server) listRepos(w http.ResponseWriter, r *http.Request) {
	repos, err := s.Store.ListRepos(r.Context())
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, repos)
}

func (s *Server) createRepo(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Name        string `json:"name"`
		URL         string `json:"url"`
		FixturePath string `json:"fixturePath"`
		Branch      string `json:"defaultBranch"`
	}
	if err := decodeJSON(r, &in); err != nil || in.URL == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "url 必填")
		return
	}
	if in.Name == "" {
		in.Name = repoNameFromURL(in.URL)
	}
	if in.FixturePath == "" {
		in.FixturePath = slug(in.Name)
	}
	repo := &store.Repo{Name: in.Name, URL: in.URL, FixturePath: in.FixturePath, DefaultBranch: in.Branch}
	if err := s.Store.CreateRepo(r.Context(), repo); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.RepoCreate, TargetType: "repo", TargetID: repo.ID, After: repo.Name})
	writeJSON(w, http.StatusCreated, repo)
}

func (s *Server) getRepo(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	repo, err := s.Store.GetRepo(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	var scan *store.ScanResult
	if sr, err := s.Store.LatestScanResult(r.Context(), id); err == nil {
		scan = sr
	}
	writeJSON(w, http.StatusOK, map[string]any{"repo": repo, "scan": scan})
}

func (s *Server) deleteRepo(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Store.DeleteRepo(r.Context(), id); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.RepoDelete, TargetType: "repo", TargetID: id})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// scanRepo enqueues a scan job (which streams progress over /ws/jobs/{id}).
func (s *Server) scanRepo(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	repo, err := s.Store.GetRepo(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	job := &store.Job{Type: "scan", RepoID: repo.ID, Trigger: "scan", Status: "created",
		CreatedByRole: reqctx.Role(r.Context())}
	if err := s.Store.CreateJob(r.Context(), job); handleStoreErr(w, err) {
		return
	}
	_ = s.Store.SetRepoScanStatus(r.Context(), id, "scanning")
	if err := s.Engine.Prepare(r.Context(), job, "queued"); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.RepoScan, TargetType: "repo", TargetID: id})
	job, _ = s.Store.GetJobWithSteps(r.Context(), job.ID)
	writeJSON(w, http.StatusAccepted, job)
}

func (s *Server) listScans(w http.ResponseWriter, r *http.Request) {
	scans, err := s.Store.ListScanResults(r.Context(), chi.URLParam(r, "id"))
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, scans)
}

func repoNameFromURL(url string) string {
	u := strings.TrimSuffix(url, ".git")
	if i := strings.LastIndexAny(u, "/:"); i >= 0 {
		u = u[i+1:]
	}
	if u == "" {
		return "repo"
	}
	return u
}

func slug(s string) string {
	s = strings.ToLower(strings.TrimSpace(s))
	s = strings.ReplaceAll(s, " ", "-")
	s = strings.TrimSuffix(s, ".git")
	return s
}
