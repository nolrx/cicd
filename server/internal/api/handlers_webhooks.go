package api

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"io"
	"net/http"
	"strings"

	"github.com/go-chi/chi/v5"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/auth"
	"igame.github.com/cicd/server/internal/scheduler"
	"igame.github.com/cicd/server/internal/store"
)

// gitWebhook receives push events (GitHub / GitLab shape) for a repo. The
// route is unauthenticated by design — callers are remote git platforms — so a
// per-repo HMAC secret is mandatory and verified before anything else.
func (s *Server) gitWebhook(w http.ResponseWriter, r *http.Request) {
	repoID := chi.URLParam(r, "repoId")
	if !s.WebhookLimiter.Allow(repoID) {
		writeError(w, http.StatusTooManyRequests, "rate_limited", "webhook 请求过于频繁")
		return
	}
	repo, err := s.Store.GetRepo(r.Context(), repoID)
	if handleStoreErr(w, err) {
		return
	}
	if repo.WebhookSecret == "" {
		writeError(w, http.StatusForbidden, "webhook_disabled", "该仓库未启用 webhook（未配置密钥）")
		return
	}

	body, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "读取请求体失败")
		return
	}
	if !verifyWebhookSignature(r, body, repo.WebhookSecret) {
		s.Audit.Write(r.Context(), audit.Params{Action: "webhook.denied", TargetType: "repo",
			TargetID: repoID, Outcome: "denied", Reason: "签名校验失败"})
		writeError(w, http.StatusForbidden, "bad_signature", "webhook 签名校验失败")
		return
	}

	branch, sha := parsePushEvent(body)
	policy, err := s.Store.GetPolicy(r.Context(), repoID)
	if err == store.ErrNotFound || (err == nil && !policy.IsEnabled) {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skipped": "自动更新未开启"})
		return
	}
	if handleStoreErr(w, err) {
		return
	}
	want := policy.Branch
	if want == "" {
		want = "main"
	}
	if branch != "" && branch != want {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skipped": "分支不匹配: " + branch})
		return
	}
	if sha == "" || sha == policy.LastCommitSHA {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skipped": "无新提交"})
		return
	}

	job, err := scheduler.TriggerAutoUpdate(r.Context(), s.Store, s.Engine, repo, policy, sha, "webhook")
	if err != nil {
		writeError(w, http.StatusInternalServerError, "internal", err.Error())
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: "webhook.push", TargetType: "repo",
		TargetID: repoID, After: sha, Reason: "branch " + branch})
	if job == nil {
		writeJSON(w, http.StatusOK, map[string]any{"ok": true, "skipped": "已有进行中的自动更新任务"})
		return
	}
	writeJSON(w, http.StatusAccepted, map[string]any{"ok": true, "jobId": job.ID, "status": job.Status})
}

// verifyWebhookSignature accepts either the GitHub HMAC header or the GitLab
// plain token header, both compared in constant time.
func verifyWebhookSignature(r *http.Request, body []byte, secret string) bool {
	if sig := r.Header.Get("X-Hub-Signature-256"); sig != "" {
		mac := hmac.New(sha256.New, []byte(secret))
		mac.Write(body)
		want := "sha256=" + hex.EncodeToString(mac.Sum(nil))
		return hmac.Equal([]byte(sig), []byte(want))
	}
	if tok := r.Header.Get("X-Gitlab-Token"); tok != "" {
		return hmac.Equal([]byte(tok), []byte(secret))
	}
	return false
}

// parsePushEvent extracts (branch, short sha) from a GitHub/GitLab push payload.
func parsePushEvent(body []byte) (branch, sha string) {
	var p struct {
		Ref   string `json:"ref"`      // refs/heads/main
		After string `json:"after"`    // pushed head sha
		SHA   string `json:"checkout_sha"` // gitlab fallback
	}
	if err := json.Unmarshal(body, &p); err != nil {
		return "", ""
	}
	branch = strings.TrimPrefix(p.Ref, "refs/heads/")
	sha = p.After
	if sha == "" {
		sha = p.SHA
	}
	if len(sha) > 7 {
		sha = sha[:7]
	}
	return branch, sha
}

// rotateWebhookSecret generates (or clears) the repo webhook secret. The value
// is returned once; only its presence is exposed afterwards.
func (s *Server) rotateWebhookSecret(w http.ResponseWriter, r *http.Request) {
	repoID := chi.URLParam(r, "repoId")
	var in struct {
		Disable bool `json:"disable"`
	}
	_ = decodeJSON(r, &in) // empty body = rotate
	if _, err := s.Store.GetRepo(r.Context(), repoID); handleStoreErr(w, err) {
		return
	}
	secret := ""
	if !in.Disable {
		var err error
		if secret, err = auth.RandomPassword(); err != nil {
			writeError(w, http.StatusInternalServerError, "internal", "生成密钥失败")
			return
		}
	}
	if err := s.Store.SetRepoWebhookSecret(r.Context(), repoID, secret); handleStoreErr(w, err) {
		return
	}
	action := "webhook.rotate"
	if in.Disable {
		action = "webhook.disable"
	}
	s.Audit.Write(r.Context(), audit.Params{Action: action, TargetType: "repo", TargetID: repoID})
	writeJSON(w, http.StatusOK, map[string]any{"secret": secret, "enabled": secret != ""})
}

// getWebhookStatus reports whether the repo has a webhook secret configured.
func (s *Server) getWebhookStatus(w http.ResponseWriter, r *http.Request) {
	repo, err := s.Store.GetRepo(r.Context(), chi.URLParam(r, "repoId"))
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"enabled": repo.WebhookSecret != ""})
}
