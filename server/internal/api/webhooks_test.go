package api

import (
	"bytes"
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"igame.github.com/cicd/server/internal/store"
)

func webhookFixture(t *testing.T, s *Server, st *store.Store) (repoID, secret string) {
	t.Helper()
	ctx := context.Background()
	sv := &store.Server{Name: "wh-srv", Host: "h", Environment: "staging", MockOutcome: "success"}
	if err := st.CreateServer(ctx, sv); err != nil {
		t.Fatal(err)
	}
	repo := &store.Repo{Name: "wh-app", URL: "git@x/wh-app.git", FixturePath: "shop-web"}
	if err := st.CreateRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	if err := st.UpsertPolicy(ctx, &store.AutoUpdatePolicy{RepoID: repo.ID, ServerID: sv.ID,
		IsEnabled: true, Branch: "main"}); err != nil {
		t.Fatal(err)
	}
	secret = "wh-secret-123"
	if err := st.SetRepoWebhookSecret(ctx, repo.ID, secret); err != nil {
		t.Fatal(err)
	}
	return repo.ID, secret
}

func pushPayload(t *testing.T, branch, sha string) []byte {
	t.Helper()
	b, err := json.Marshal(map[string]any{"ref": "refs/heads/" + branch, "after": sha})
	if err != nil {
		t.Fatal(err)
	}
	return b
}

func githubSig(secret string, body []byte) string {
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write(body)
	return "sha256=" + hex.EncodeToString(mac.Sum(nil))
}

func postWebhook(h http.Handler, repoID string, body []byte, headers map[string]string) *httptest.ResponseRecorder {
	req := httptest.NewRequest("POST", "/api/webhooks/git/"+repoID, bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestWebhookCreatesJobWithValidSignature(t *testing.T) {
	s, st := testServer(t)
	h := s.Router()
	repoID, secret := webhookFixture(t, s, st)

	body := pushPayload(t, "main", "abcdef1234567890")
	rec := postWebhook(h, repoID, body, map[string]string{"X-Hub-Signature-256": githubSig(secret, body)})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("want 202, got %d: %s", rec.Code, rec.Body.String())
	}

	jobs, _ := st.ListJobs(context.Background(), store.JobFilter{Type: "auto_update", RepoID: repoID})
	if len(jobs) != 1 || jobs[0].Trigger != "webhook" {
		t.Fatalf("auto_update job missing/wrong: %+v", jobs)
	}
	// policy last sha advanced to the short sha
	p, _ := st.GetPolicy(context.Background(), repoID)
	if p.LastCommitSHA != "abcdef1" {
		t.Fatalf("last sha = %q", p.LastCommitSHA)
	}
}

func TestWebhookRejectsBadSignature(t *testing.T) {
	s, st := testServer(t)
	h := s.Router()
	repoID, _ := webhookFixture(t, s, st)

	body := pushPayload(t, "main", "abcdef1234567890")
	rec := postWebhook(h, repoID, body, map[string]string{"X-Hub-Signature-256": githubSig("wrong", body)})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("want 403, got %d", rec.Code)
	}
	// no header at all is also rejected
	rec = postWebhook(h, repoID, body, nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("missing header: want 403, got %d", rec.Code)
	}
	jobs, _ := st.ListJobs(context.Background(), store.JobFilter{Type: "auto_update", RepoID: repoID})
	if len(jobs) != 0 {
		t.Fatalf("job created despite bad signature")
	}
	// the denial is audited
	entries, _ := st.ListAudit(context.Background(), store.AuditFilter{Outcome: "denied"})
	found := false
	for _, e := range entries {
		if e.Action == "webhook.denied" {
			found = true
		}
	}
	if !found {
		t.Fatal("webhook denial not audited")
	}
}

func TestWebhookSkipsOtherBranchAndGitlabToken(t *testing.T) {
	s, st := testServer(t)
	h := s.Router()
	repoID, secret := webhookFixture(t, s, st)

	// branch mismatch -> 200 skipped
	body := pushPayload(t, "develop", "abcdef1234567890")
	rec := postWebhook(h, repoID, body, map[string]string{"X-Hub-Signature-256": githubSig(secret, body)})
	if rec.Code != http.StatusOK {
		t.Fatalf("branch mismatch: want 200, got %d", rec.Code)
	}

	// gitlab-style token works
	body = pushPayload(t, "main", "1234567890abcdef")
	rec = postWebhook(h, repoID, body, map[string]string{"X-Gitlab-Token": secret})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("gitlab token: want 202, got %d: %s", rec.Code, rec.Body.String())
	}
	jobs, _ := st.ListJobs(context.Background(), store.JobFilter{Type: "auto_update", RepoID: repoID})
	if len(jobs) != 1 {
		t.Fatalf("want 1 job, got %d", len(jobs))
	}
}

func TestWebhookDisabledWithoutSecret(t *testing.T) {
	s, st := testServer(t)
	h := s.Router()
	ctx := context.Background()
	repo := &store.Repo{Name: "nosecret", URL: "u", FixturePath: "shop-web"}
	_ = st.CreateRepo(ctx, repo)

	rec := postWebhook(h, repo.ID, pushPayload(t, "main", "aaa"), nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("want 403 when secret unset, got %d", rec.Code)
	}
}

func TestRotateWebhookSecretEndpoint(t *testing.T) {
	s, st := testServer(t)
	h := s.Router()
	ctx := context.Background()
	repo := &store.Repo{Name: "rot", URL: "u", FixturePath: "shop-web"}
	_ = st.CreateRepo(ctx, repo)

	// admin rotates -> secret returned once
	rec := do(t, h, "POST", "/api/projects/"+repo.ID+"/webhook", "admin", map[string]any{})
	if rec.Code != http.StatusOK {
		t.Fatalf("rotate: %d %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data struct {
			Secret  string `json:"secret"`
			Enabled bool   `json:"enabled"`
		} `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &out); err != nil {
		t.Fatal(err)
	}
	if !out.Data.Enabled || out.Data.Secret == "" {
		t.Fatalf("rotate result: %+v", out.Data)
	}
	got, _ := st.GetRepo(ctx, repo.ID)
	if got.WebhookSecret != out.Data.Secret {
		t.Fatal("secret not persisted")
	}

	// viewer cannot rotate
	rec = do(t, h, "POST", "/api/projects/"+repo.ID+"/webhook", "viewer", map[string]any{})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer rotate: want 403, got %d", rec.Code)
	}

	// secret never leaks via repo APIs
	rec = do(t, h, "GET", "/api/repos/"+repo.ID, "admin", nil)
	if bytes.Contains(rec.Body.Bytes(), []byte(out.Data.Secret)) {
		t.Fatal("webhook secret leaked in repo response")
	}
}
