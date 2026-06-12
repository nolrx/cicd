package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"igame.github.com/cicd/server/internal/auth"
	"igame.github.com/cicd/server/internal/config"
	"igame.github.com/cicd/server/internal/engine"
	"igame.github.com/cicd/server/internal/store"
	"igame.github.com/cicd/server/internal/ws"
)

func testServer(t *testing.T) (*Server, *store.Store) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// DevAuth preserves the original header-driven role behavior for tests.
	cfg := config.Config{DataDir: dir, DBPath: filepath.Join(dir, "test.db"), DevAuth: true}
	if err := store.EnsureFixtures(cfg.FixturesDir()); err != nil {
		t.Fatalf("fixtures: %v", err)
	}
	hub := ws.NewHub()
	eng := engine.New(st, hub, cfg.FixturesDir(), cfg.RuntimeDir(), 1, 0)
	return NewServer(st, cfg, hub, eng), st
}

func do(t *testing.T, h http.Handler, method, path, role string, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		if err := json.NewEncoder(&buf).Encode(body); err != nil {
			t.Fatalf("encode: %v", err)
		}
	}
	req := httptest.NewRequest(method, path, &buf)
	if role != "" {
		req.Header.Set("X-Role", role)
	}
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestViewerForbiddenAndAudited(t *testing.T) {
	s, st := testServer(t)
	h := s.Router()

	// viewer cannot create servers
	rec := do(t, h, "POST", "/api/servers", "viewer",
		map[string]any{"name": "x", "host": "h", "environment": "dev"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("want 403, got %d: %s", rec.Code, rec.Body.String())
	}

	// the denial is audited
	entries, err := st.ListAudit(context.Background(), store.AuditFilter{Outcome: "denied"})
	if err != nil || len(entries) == 0 {
		t.Fatalf("denied audit entry missing: %v", err)
	}
	if entries[0].ActorRole != "viewer" || entries[0].Action != "server.create" {
		t.Fatalf("audit fields wrong: %+v", entries[0])
	}

	// operator can create servers
	rec = do(t, h, "POST", "/api/servers", "operator",
		map[string]any{"name": "x", "host": "h", "environment": "dev"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("operator create: want 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// operator cannot delete; admin can
	var created struct {
		Data store.Server `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	rec = do(t, h, "DELETE", "/api/servers/"+created.Data.ID, "operator", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator delete: want 403, got %d", rec.Code)
	}
	rec = do(t, h, "DELETE", "/api/servers/"+created.Data.ID, "admin", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin delete: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestProdReleaseRequiresConfirmation(t *testing.T) {
	s, st := testServer(t)
	h := s.Router()
	ctx := context.Background()

	sv := &store.Server{Name: "prod-web-01", Host: "h", Environment: "prod", MockOutcome: "success"}
	_ = st.CreateServer(ctx, sv)
	repo := &store.Repo{Name: "app", URL: "u", FixturePath: "shop-web"}
	_ = st.CreateRepo(ctx, repo)

	// without confirm -> 428
	rec := do(t, h, "POST", "/api/jobs/release", "operator",
		map[string]any{"repoId": repo.ID, "serverId": sv.ID})
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("want 428, got %d: %s", rec.Code, rec.Body.String())
	}

	// wrong confirmText -> 428
	rec = do(t, h, "POST", "/api/jobs/release", "operator",
		map[string]any{"repoId": repo.ID, "serverId": sv.ID, "confirm": true, "confirmText": "nope"})
	if rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("wrong text: want 428, got %d", rec.Code)
	}

	// correct confirm -> 202 accepted, job queued with steps
	rec = do(t, h, "POST", "/api/jobs/release", "operator",
		map[string]any{"repoId": repo.ID, "serverId": sv.ID, "confirm": true, "confirmText": "prod-web-01"})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("confirmed: want 202, got %d: %s", rec.Code, rec.Body.String())
	}
	var out struct {
		Data store.Job `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &out)
	if out.Data.Status != "queued" || !out.Data.ProdConfirmed || len(out.Data.Steps) != 8 {
		t.Fatalf("job wrong: status=%s confirmed=%v steps=%d",
			out.Data.Status, out.Data.ProdConfirmed, len(out.Data.Steps))
	}

	// non-prod target needs no confirm
	dev := &store.Server{Name: "dev-box", Host: "h", Environment: "dev", MockOutcome: "success"}
	_ = st.CreateServer(ctx, dev)
	rec = do(t, h, "POST", "/api/jobs/release", "operator",
		map[string]any{"repoId": repo.ID, "serverId": dev.ID})
	if rec.Code != http.StatusAccepted {
		t.Fatalf("dev release: want 202, got %d: %s", rec.Code, rec.Body.String())
	}
}

// loginAs performs a real login and returns the session + csrf cookies.
func loginAs(t *testing.T, h http.Handler, username, password string) []*http.Cookie {
	t.Helper()
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(map[string]any{"username": username, "password": password})
	req := httptest.NewRequest("POST", "/api/auth/login", &buf)
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("login %s: want 200, got %d: %s", username, rec.Code, rec.Body.String())
	}
	return rec.Result().Cookies()
}

func cookieValue(cookies []*http.Cookie, name string) string {
	for _, c := range cookies {
		if c.Name == name {
			return c.Value
		}
	}
	return ""
}

// doAuthed sends a request with session cookies and the CSRF header set.
func doAuthed(t *testing.T, h http.Handler, method, path string, cookies []*http.Cookie, body any) *httptest.ResponseRecorder {
	t.Helper()
	var buf bytes.Buffer
	if body != nil {
		_ = json.NewEncoder(&buf).Encode(body)
	}
	req := httptest.NewRequest(method, path, &buf)
	req.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		req.AddCookie(c)
	}
	if csrf := cookieValue(cookies, "cicd_csrf"); csrf != "" {
		req.Header.Set("X-CSRF-Token", csrf)
	}
	rec := httptest.NewRecorder()
	h.ServeHTTP(rec, req)
	return rec
}

func TestRealAuthFlow(t *testing.T) {
	s, st := testServer(t)
	s.Cfg.DevAuth = false // exercise the real auth path
	h := s.Router()
	ctx := context.Background()

	hash, _ := auth.HashPassword("correct-horse-1")
	_ = st.CreateUser(ctx, &store.User{Username: "alice", PasswordHash: hash, Role: "admin", IsActive: true})

	// unauthenticated API access -> 401
	rec := do(t, h, "GET", "/api/servers", "", nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("unauthed: want 401, got %d", rec.Code)
	}

	// X-Role header is NOT trusted without DevAuth
	rec = do(t, h, "POST", "/api/servers", "admin", map[string]any{"name": "x", "host": "h", "environment": "dev"})
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("X-Role spoof: want 401, got %d", rec.Code)
	}

	// wrong password -> 401, audited as denied
	var buf bytes.Buffer
	_ = json.NewEncoder(&buf).Encode(map[string]any{"username": "alice", "password": "wrong"})
	req := httptest.NewRequest("POST", "/api/auth/login", &buf)
	req.Header.Set("Content-Type", "application/json")
	wrongRec := httptest.NewRecorder()
	h.ServeHTTP(wrongRec, req)
	if wrongRec.Code != http.StatusUnauthorized {
		t.Fatalf("wrong pw: want 401, got %d", wrongRec.Code)
	}
	if entries, _ := st.ListAudit(ctx, store.AuditFilter{Action: "auth.login", Outcome: "denied"}); len(entries) == 0 {
		t.Fatal("failed login not audited")
	}

	// real login works; session cookie + csrf cookie issued
	cookies := loginAs(t, h, "alice", "correct-horse-1")
	if cookieValue(cookies, "cicd_session") == "" || cookieValue(cookies, "cicd_csrf") == "" {
		t.Fatalf("cookies missing: %+v", cookies)
	}

	// GET with session works
	rec = doAuthed(t, h, "GET", "/api/auth/me", cookies, nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("alice")) {
		t.Fatalf("me: %d %s", rec.Code, rec.Body.String())
	}

	// mutation without CSRF header -> 403
	reqNoCSRF := httptest.NewRequest("POST", "/api/servers", bytes.NewBufferString(`{"name":"x","host":"h","environment":"dev"}`))
	reqNoCSRF.Header.Set("Content-Type", "application/json")
	for _, c := range cookies {
		reqNoCSRF.AddCookie(c)
	}
	recNoCSRF := httptest.NewRecorder()
	h.ServeHTTP(recNoCSRF, reqNoCSRF)
	if recNoCSRF.Code != http.StatusForbidden {
		t.Fatalf("missing csrf: want 403, got %d", recNoCSRF.Code)
	}

	// mutation with CSRF header succeeds (admin role from the user record)
	rec = doAuthed(t, h, "POST", "/api/servers", cookies, map[string]any{"name": "x", "host": "h", "environment": "dev"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("authed create: want 201, got %d: %s", rec.Code, rec.Body.String())
	}

	// audit rows carry the username
	if entries, _ := st.ListAudit(ctx, store.AuditFilter{Action: "server.create"}); len(entries) == 0 || entries[0].ActorUser != "alice" {
		t.Fatalf("audit actorUser missing: %+v", entries)
	}

	// logout invalidates the session
	rec = doAuthed(t, h, "POST", "/api/auth/logout", cookies, nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("logout: %d", rec.Code)
	}
	rec = doAuthed(t, h, "GET", "/api/servers", cookies, nil)
	if rec.Code != http.StatusUnauthorized {
		t.Fatalf("after logout: want 401, got %d", rec.Code)
	}
}

func TestLoginRateLimit(t *testing.T) {
	s, st := testServer(t)
	s.Cfg.DevAuth = false
	h := s.Router()
	ctx := context.Background()

	hash, _ := auth.HashPassword("correct-horse-1")
	_ = st.CreateUser(ctx, &store.User{Username: "bob", PasswordHash: hash, Role: "viewer", IsActive: true})

	attempt := func() int {
		var buf bytes.Buffer
		_ = json.NewEncoder(&buf).Encode(map[string]any{"username": "bob", "password": "nope"})
		req := httptest.NewRequest("POST", "/api/auth/login", &buf)
		req.Header.Set("Content-Type", "application/json")
		rec := httptest.NewRecorder()
		h.ServeHTTP(rec, req)
		return rec.Code
	}
	for i := 0; i < 5; i++ {
		if code := attempt(); code != http.StatusUnauthorized {
			t.Fatalf("attempt %d: want 401, got %d", i, code)
		}
	}
	if code := attempt(); code != http.StatusTooManyRequests {
		t.Fatalf("6th attempt: want 429, got %d", code)
	}
}

func TestUserManagementAdminOnly(t *testing.T) {
	s, st := testServer(t)
	s.Cfg.DevAuth = false
	h := s.Router()
	ctx := context.Background()

	adminHash, _ := auth.HashPassword("admin-pass-123")
	opHash, _ := auth.HashPassword("operator-pass-1")
	_ = st.CreateUser(ctx, &store.User{Username: "root", PasswordHash: adminHash, Role: "admin", IsActive: true})
	_ = st.CreateUser(ctx, &store.User{Username: "op", PasswordHash: opHash, Role: "operator", IsActive: true})

	opCookies := loginAs(t, h, "op", "operator-pass-1")
	rec := doAuthed(t, h, "POST", "/api/users", opCookies,
		map[string]any{"username": "eve", "password": "password-123", "role": "viewer"})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator create user: want 403, got %d", rec.Code)
	}

	adminCookies := loginAs(t, h, "root", "admin-pass-123")
	rec = doAuthed(t, h, "POST", "/api/users", adminCookies,
		map[string]any{"username": "eve", "password": "password-123", "role": "viewer"})
	if rec.Code != http.StatusCreated {
		t.Fatalf("admin create user: want 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("password-123")) || bytes.Contains(rec.Body.Bytes(), []byte("passwordHash")) {
		t.Fatal("password material leaked in response")
	}

	// last-admin protection
	rec = doAuthed(t, h, "PUT", "/api/users/"+userID(t, st, "root"), adminCookies,
		map[string]any{"role": "viewer", "isActive": true})
	if rec.Code != http.StatusConflict {
		t.Fatalf("demote last admin: want 409, got %d: %s", rec.Code, rec.Body.String())
	}
}

func userID(t *testing.T, st *store.Store, username string) string {
	t.Helper()
	u, err := st.GetUserByUsername(context.Background(), username)
	if err != nil {
		t.Fatalf("get user %s: %v", username, err)
	}
	return u.ID
}

func TestSSHKeyLifecycle(t *testing.T) {
	s, st := testServer(t)
	h := s.Router()
	ctx := context.Background()

	const pem = "-----BEGIN OPENSSH PRIVATE KEY-----\nb3BlbnNzaC1rZXktdjEAAAAA\n-----END OPENSSH PRIVATE KEY-----"

	// viewer cannot upload, and the denial is audited
	rec := do(t, h, "POST", "/api/keys", "viewer", map[string]any{"name": "k1", "privateKey": pem})
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer upload: want 403, got %d", rec.Code)
	}
	entries, _ := st.ListAudit(ctx, store.AuditFilter{Action: "key.create", Outcome: "denied"})
	if len(entries) == 0 {
		t.Fatal("denied upload not audited")
	}

	// operator uploads; response carries fingerprint but never the plaintext
	rec = do(t, h, "POST", "/api/keys", "operator", map[string]any{"name": "k1", "privateKey": pem})
	if rec.Code != http.StatusCreated {
		t.Fatalf("upload: want 201, got %d: %s", rec.Code, rec.Body.String())
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("b3BlbnNzaC1rZXktdjEAAAAA")) {
		t.Fatal("private key leaked in create response")
	}
	var created struct {
		Data store.SSHKey `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &created)
	keyID := created.Data.ID
	if keyID == "" || !bytes.HasPrefix([]byte(created.Data.Fingerprint), []byte("SHA256:")) {
		t.Fatalf("key fields wrong: %+v", created.Data)
	}
	if created.Data.PublicKey == "" {
		t.Fatal("mock public key not derived")
	}

	// duplicate name -> 409; malformed key -> 400
	rec = do(t, h, "POST", "/api/keys", "operator", map[string]any{"name": "k1", "privateKey": pem})
	if rec.Code != http.StatusConflict {
		t.Fatalf("duplicate: want 409, got %d", rec.Code)
	}
	rec = do(t, h, "POST", "/api/keys", "operator", map[string]any{"name": "k2", "privateKey": "not a key"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("malformed: want 400, got %d", rec.Code)
	}

	// list never contains plaintext
	rec = do(t, h, "GET", "/api/keys", "viewer", nil)
	if rec.Code != http.StatusOK || bytes.Contains(rec.Body.Bytes(), []byte("b3BlbnNzaC1rZXktdjEAAAAA")) {
		t.Fatalf("list: code=%d leak=%v", rec.Code, bytes.Contains(rec.Body.Bytes(), []byte("b3BlbnNzaC1rZXktdjEAAAAA")))
	}

	// viewer cannot reveal; operator reveal returns plaintext and is audited
	rec = do(t, h, "GET", "/api/keys/"+keyID+"/reveal", "viewer", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer reveal: want 403, got %d", rec.Code)
	}
	rec = do(t, h, "GET", "/api/keys/"+keyID+"/reveal", "operator", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("b3BlbnNzaC1rZXktdjEAAAAA")) {
		t.Fatalf("operator reveal failed: %d", rec.Code)
	}
	if entries, _ := st.ListAudit(ctx, store.AuditFilter{Action: "key.reveal"}); len(entries) == 0 {
		t.Fatal("reveal not audited")
	}

	// bind to a server; bogus key id is rejected
	rec = do(t, h, "POST", "/api/servers", "operator",
		map[string]any{"name": "web-1", "host": "h", "environment": "dev", "sshKeyId": "key_nope"})
	if rec.Code != http.StatusBadRequest {
		t.Fatalf("bogus key bind: want 400, got %d", rec.Code)
	}
	rec = do(t, h, "POST", "/api/servers", "operator",
		map[string]any{"name": "web-1", "host": "h", "environment": "dev", "sshKeyId": keyID})
	if rec.Code != http.StatusCreated {
		t.Fatalf("bind create: want 201, got %d: %s", rec.Code, rec.Body.String())
	}
	var sv struct {
		Data store.Server `json:"data"`
	}
	_ = json.Unmarshal(rec.Body.Bytes(), &sv)
	if sv.Data.SSHKeyID != keyID {
		t.Fatalf("sshKeyId not persisted: %+v", sv.Data)
	}

	// operator cannot delete keys; admin blocked while referenced (409)
	rec = do(t, h, "DELETE", "/api/keys/"+keyID, "operator", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("operator delete: want 403, got %d", rec.Code)
	}
	rec = do(t, h, "DELETE", "/api/keys/"+keyID, "admin", nil)
	if rec.Code != http.StatusConflict {
		t.Fatalf("referenced delete: want 409, got %d: %s", rec.Code, rec.Body.String())
	}
	if !bytes.Contains(rec.Body.Bytes(), []byte("web-1")) {
		t.Fatalf("409 message should name the server: %s", rec.Body.String())
	}

	// unbind (empty sshKeyId), then admin delete succeeds
	rec = do(t, h, "PUT", "/api/servers/"+sv.Data.ID, "operator",
		map[string]any{"name": "web-1", "host": "h", "environment": "dev", "port": 22,
			"tags": []string{}, "mockOutcome": "success", "mockLatencyMs": 0, "sshKeyId": ""})
	if rec.Code != http.StatusOK {
		t.Fatalf("unbind: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	rec = do(t, h, "DELETE", "/api/keys/"+keyID, "admin", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("admin delete: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
}

func TestConfigSecretMaskingAndReveal(t *testing.T) {
	s, st := testServer(t)
	h := s.Router()
	ctx := context.Background()

	sv := &store.Server{Name: "s1", Host: "h", Environment: "dev"}
	_ = st.CreateServer(ctx, sv)
	cf, _ := st.UpsertConfigFile(ctx, sv.ID, "config/db.env", "env")
	_, _ = st.CreateConfigVersion(ctx, &store.ConfigVersion{ConfigFileID: cf.ID,
		Content: "DB_PASSWORD=topsecret\nLOG_LEVEL=info\n", SecretPaths: store.StringSlice{"DB_PASSWORD"}})

	// read is masked for everyone
	rec := do(t, h, "GET", "/api/configs/"+cf.ID, "admin", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("get config: %d", rec.Code)
	}
	if bytes.Contains(rec.Body.Bytes(), []byte("topsecret")) {
		t.Fatal("plaintext leaked in masked read")
	}

	// viewer cannot reveal
	rec = do(t, h, "GET", "/api/configs/"+cf.ID+"/reveal", "viewer", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer reveal: want 403, got %d", rec.Code)
	}

	// operator reveal returns plaintext and is audited
	rec = do(t, h, "GET", "/api/configs/"+cf.ID+"/reveal", "operator", nil)
	if rec.Code != http.StatusOK || !bytes.Contains(rec.Body.Bytes(), []byte("topsecret")) {
		t.Fatalf("operator reveal failed: %d", rec.Code)
	}
	entries, _ := st.ListAudit(ctx, store.AuditFilter{Action: "config.reveal"})
	if len(entries) == 0 {
		t.Fatal("reveal not audited")
	}
}
