package api

import (
	"crypto/rand"
	"encoding/hex"
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/rbac"
	"igame.github.com/cicd/server/internal/reqctx"
	"igame.github.com/cicd/server/internal/store"
)

func (s *Server) listJobs(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	f := store.JobFilter{Type: q.Get("type"), Status: q.Get("status"), RepoID: q.Get("repoId"), Limit: limit}
	jobs, err := s.Store.ListJobs(r.Context(), f)
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, jobs)
}

func (s *Server) getJob(w http.ResponseWriter, r *http.Request) {
	job, err := s.Store.GetJobWithSteps(r.Context(), chi.URLParam(r, "id"))
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, job)
}

type deployInput struct {
	RepoID      string `json:"repoId"`
	ServerID    string `json:"serverId"`
	HistoryID   string `json:"historyId"`
	Confirm     bool   `json:"confirm"`
	ConfirmText string `json:"confirmText"`
}

// createRelease enqueues a manual release. Prod targets require an inline
// confirmation (confirm + confirmText == server name), enforced server-side.
func (s *Server) createRelease(w http.ResponseWriter, r *http.Request) {
	var in deployInput
	if err := decodeJSON(r, &in); err != nil || in.RepoID == "" || in.ServerID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "repoId/serverId 必填")
		return
	}
	repo, err := s.Store.GetRepo(r.Context(), in.RepoID)
	if handleStoreErr(w, err) {
		return
	}
	server, err := s.Store.GetServer(r.Context(), in.ServerID)
	if handleStoreErr(w, err) {
		return
	}
	if !s.confirmProd(w, r, server, in.Confirm, in.ConfirmText) {
		return
	}
	job := &store.Job{Type: "release", RepoID: repo.ID, ServerID: server.ID, Environment: server.Environment,
		Trigger: "manual", Status: "created", ProdConfirmed: server.Environment == "prod",
		CreatedByRole: reqctx.Role(r.Context())}
	s.enqueueAndRespond(w, r, job, rbac.JobRelease)
}

// createRollback enqueues a rollback to a prior successful release.
func (s *Server) createRollback(w http.ResponseWriter, r *http.Request) {
	var in deployInput
	if err := decodeJSON(r, &in); err != nil || in.HistoryID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "historyId 必填")
		return
	}
	hist, err := s.Store.GetHistory(r.Context(), in.HistoryID)
	if handleStoreErr(w, err) {
		return
	}
	repo, err := s.Store.GetRepo(r.Context(), hist.RepoID)
	if handleStoreErr(w, err) {
		return
	}
	serverID := in.ServerID
	if serverID == "" {
		serverID = hist.ServerID
	}
	server, err := s.Store.GetServer(r.Context(), serverID)
	if handleStoreErr(w, err) {
		return
	}
	if !s.confirmProd(w, r, server, in.Confirm, in.ConfirmText) {
		return
	}
	job := &store.Job{Type: "rollback", RepoID: repo.ID, ServerID: server.ID, Environment: server.Environment,
		Trigger: "manual", Status: "created", RollbackHistoryID: hist.ID, TargetVersion: hist.Version,
		ProdConfirmed: server.Environment == "prod", CreatedByRole: reqctx.Role(r.Context())}
	s.enqueueAndRespond(w, r, job, rbac.JobRollback)
}

// confirmProd enforces prod confirmation server-side; returns false (and writes
// a 428) when a prod target lacks a valid confirmation.
func (s *Server) confirmProd(w http.ResponseWriter, r *http.Request, server *store.Server, confirm bool, confirmText string) bool {
	if server.Environment != "prod" {
		return true
	}
	if confirm && confirmText == server.Name {
		s.Audit.Write(r.Context(), audit.Params{Action: "prod.confirm", TargetType: "server", TargetID: server.ID,
			Reason: "prod deploy confirmed"})
		return true
	}
	writeErrorDetails(w, http.StatusPreconditionRequired, "confirmation_required",
		"生产环境操作需要二次确认", map[string]any{"environment": "prod", "expected": server.Name})
	return false
}

func (s *Server) enqueueAndRespond(w http.ResponseWriter, r *http.Request, job *store.Job, action string) {
	if err := s.Store.CreateJob(r.Context(), job); handleStoreErr(w, err) {
		return
	}
	if err := s.Engine.Prepare(r.Context(), job, "queued"); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: action, TargetType: "job", TargetID: job.ID,
		Reason: job.Type + " -> " + job.Environment})
	full, _ := s.Store.GetJobWithSteps(r.Context(), job.ID)
	writeJSON(w, http.StatusAccepted, full)
}

func (s *Server) approveJob(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	job, err := s.Store.GetJob(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	if job.Status != "pending_approval" {
		writeError(w, http.StatusConflict, "conflict", "任务不处于待审批状态")
		return
	}
	if err := s.Store.UpdateJobStatus(r.Context(), id, "queued"); handleStoreErr(w, err) {
		return
	}
	s.Engine.Wake()
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.JobApprove, TargetType: "job", TargetID: id})
	full, _ := s.Store.GetJobWithSteps(r.Context(), id)
	writeJSON(w, http.StatusOK, full)
}

func (s *Server) rejectJob(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	job, err := s.Store.GetJob(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	if job.Status != "pending_approval" {
		writeError(w, http.StatusConflict, "conflict", "任务不处于待审批状态")
		return
	}
	if err := s.Store.UpdateJobStatus(r.Context(), id, "rejected"); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.JobReject, TargetType: "job", TargetID: id})
	full, _ := s.Store.GetJobWithSteps(r.Context(), id)
	writeJSON(w, http.StatusOK, full)
}

func (s *Server) cancelJob(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	job, err := s.Store.GetJob(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	switch job.Status {
	case "created", "pending_approval", "queued":
		if err := s.Store.UpdateJobStatus(r.Context(), id, "cancelled"); handleStoreErr(w, err) {
			return
		}
	case "running":
		// 引擎中断正在执行的步骤；状态由引擎落库为 cancelled
		if !s.Engine.Cancel(id) {
			writeError(w, http.StatusConflict, "conflict", "任务刚刚结束，无法取消")
			return
		}
	default:
		writeError(w, http.StatusConflict, "conflict", "任务已结束，无法取消")
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.JobCancel, TargetType: "job", TargetID: id})
	full, _ := s.Store.GetJobWithSteps(r.Context(), id)
	writeJSON(w, http.StatusOK, full)
}

// ---- project (repo) auto-update + history --------------------------------

func (s *Server) projectHistory(w http.ResponseWriter, r *http.Request) {
	hist, err := s.Store.ListHistory(r.Context(), chi.URLParam(r, "repoId"))
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, hist)
}

func (s *Server) getAutoUpdate(w http.ResponseWriter, r *http.Request) {
	repoID := chi.URLParam(r, "repoId")
	p, err := s.Store.GetPolicy(r.Context(), repoID)
	if err == store.ErrNotFound {
		writeJSON(w, http.StatusOK, &store.AutoUpdatePolicy{RepoID: repoID, RequiresApproval: true, Branch: "main"})
		return
	}
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, p)
}

func (s *Server) setAutoUpdate(w http.ResponseWriter, r *http.Request) {
	repoID := chi.URLParam(r, "repoId")
	var in struct {
		IsEnabled        bool   `json:"isEnabled"`
		RequiresApproval bool   `json:"requiresApproval"`
		Branch           string `json:"branch"`
		ServerID         string `json:"serverId"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "无效的请求体")
		return
	}
	p := &store.AutoUpdatePolicy{RepoID: repoID, IsEnabled: in.IsEnabled, RequiresApproval: in.RequiresApproval,
		Branch: in.Branch, ServerID: in.ServerID}
	if err := s.Store.UpsertPolicy(r.Context(), p); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.AutoUpdateToggle, TargetType: "repo", TargetID: repoID,
		After: boolText(in.IsEnabled)})
	p, _ = s.Store.GetPolicy(r.Context(), repoID)
	writeJSON(w, http.StatusOK, p)
}

// simulateCommit fakes a new upstream commit, creating an auto_update job that is
// queued directly or held for approval per policy.
func (s *Server) simulateCommit(w http.ResponseWriter, r *http.Request) {
	repoID := chi.URLParam(r, "repoId")
	repo, err := s.Store.GetRepo(r.Context(), repoID)
	if handleStoreErr(w, err) {
		return
	}
	policy, err := s.Store.GetPolicy(r.Context(), repoID)
	if err == store.ErrNotFound || (err == nil && !policy.IsEnabled) {
		writeError(w, http.StatusBadRequest, "autoupdate_disabled", "该项目未开启自动更新")
		return
	}
	if handleStoreErr(w, err) {
		return
	}
	if policy.ServerID == "" {
		writeError(w, http.StatusBadRequest, "no_target", "自动更新未配置目标服务器")
		return
	}
	server, err := s.Store.GetServer(r.Context(), policy.ServerID)
	if handleStoreErr(w, err) {
		return
	}
	if server.Driver == "ssh" {
		writeError(w, http.StatusBadRequest, "real_server",
			"SSH 服务器不支持模拟提交，请使用 webhook 或等待轮询检测真实提交")
		return
	}
	sha := shortSHA()
	_ = s.Store.SetPolicyLastCommit(r.Context(), repoID, sha)

	target := "queued"
	if policy.RequiresApproval {
		target = "pending_approval"
	}
	job := &store.Job{Type: "auto_update", RepoID: repo.ID, ServerID: server.ID, Environment: server.Environment,
		Trigger: "simulate", Status: "created", RequiresApproval: policy.RequiresApproval, ProdConfirmed: true,
		CreatedByRole: reqctx.Role(r.Context())}
	if err := s.Store.CreateJob(r.Context(), job); handleStoreErr(w, err) {
		return
	}
	if err := s.Engine.Prepare(r.Context(), job, target); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.SimulateCommit, TargetType: "repo", TargetID: repoID,
		After: sha, Reason: "detected commit " + sha})
	_, _ = s.Store.InsertAppLog(r.Context(), "info", "scheduler", "", "检测到 "+repo.Name+" 新提交 "+sha)
	full, _ := s.Store.GetJobWithSteps(r.Context(), job.ID)
	writeJSON(w, http.StatusAccepted, full)
}

func boolText(b bool) string {
	if b {
		return "enabled"
	}
	return "disabled"
}

func shortSHA() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "0000000"
	}
	return hex.EncodeToString(b[:])[:7]
}
