package store

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"igame.github.com/cicd/server/internal/store/migrations"
)

func testStore(t *testing.T) *Store {
	t.Helper()
	dir := t.TempDir()
	st, err := Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	return st
}

func TestMigrateIdempotent(t *testing.T) {
	st := testStore(t)
	// applying again must be a no-op
	if err := st.Migrate(); err != nil {
		t.Fatalf("second migrate: %v", err)
	}
	var n int
	if err := st.DB.QueryRow(`SELECT COUNT(1) FROM schema_migrations`).Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	files, err := migrations.FS.ReadDir(".")
	if err != nil {
		t.Fatalf("read migrations: %v", err)
	}
	want := 0
	for _, f := range files {
		if strings.HasSuffix(f.Name(), ".sql") {
			want++
		}
	}
	if n != want {
		t.Fatalf("want %d applied migrations, got %d", want, n)
	}
}

func TestServerCRUDAndStatus(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	sv := &Server{Name: "prod-web-01", Host: "10.0.0.1", Environment: "prod", MockOutcome: "timeout"}
	if err := st.CreateServer(ctx, sv); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.GetServer(ctx, sv.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "prod-web-01" || got.Port != 22 || got.Status != "unknown" {
		t.Fatalf("unexpected server: %+v", got)
	}

	if err := st.SetServerStatus(ctx, sv.ID, "error", "SSH timeout"); err != nil {
		t.Fatalf("set status: %v", err)
	}
	got, _ = st.GetServer(ctx, sv.ID)
	if got.Status != "error" || got.LastError != "SSH timeout" || got.LastCheckedAt == 0 {
		t.Fatalf("status not persisted: %+v", got)
	}

	if err := st.DeleteServer(ctx, sv.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetServer(ctx, sv.ID); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestSSHKeyCRUDAndReferences(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	k := &SSHKey{Name: "deploy", Fingerprint: "SHA256:abc", PublicKey: "ssh-ed25519 AAAA", PrivateKey: "-----BEGIN OPENSSH PRIVATE KEY-----\nx\n-----END OPENSSH PRIVATE KEY-----"}
	if err := st.CreateSSHKey(ctx, k); err != nil {
		t.Fatalf("create: %v", err)
	}
	got, err := st.GetSSHKey(ctx, k.ID)
	if err != nil {
		t.Fatalf("get: %v", err)
	}
	if got.Name != "deploy" || got.PrivateKey != k.PrivateKey {
		t.Fatalf("unexpected key: %+v", got)
	}

	// duplicate name violates UNIQUE
	if err := st.CreateSSHKey(ctx, &SSHKey{Name: "deploy", Fingerprint: "f", PrivateKey: "p"}); err == nil {
		t.Fatal("want UNIQUE violation for duplicate name")
	}

	// bind to a server, reference check must see it
	sv := &Server{Name: "prod-web-01", Host: "10.0.0.1", Environment: "prod", SSHKeyID: k.ID}
	if err := st.CreateServer(ctx, sv); err != nil {
		t.Fatalf("create server: %v", err)
	}
	gotSv, _ := st.GetServer(ctx, sv.ID)
	if gotSv.SSHKeyID != k.ID {
		t.Fatalf("server ssh key not persisted: %+v", gotSv)
	}
	names, err := st.ServersUsingSSHKey(ctx, k.ID)
	if err != nil || len(names) != 1 || names[0] != "prod-web-01" {
		t.Fatalf("references wrong: %v err=%v", names, err)
	}

	// unbind via update (empty -> NULL), then reference list is empty
	gotSv.SSHKeyID = ""
	if err := st.UpdateServer(ctx, gotSv); err != nil {
		t.Fatalf("update server: %v", err)
	}
	names, _ = st.ServersUsingSSHKey(ctx, k.ID)
	if len(names) != 0 {
		t.Fatalf("want no references after unbind, got %v", names)
	}

	if err := st.DeleteSSHKey(ctx, k.ID); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, err := st.GetSSHKey(ctx, k.ID); err != ErrNotFound {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
}

func TestRecordHistoryUpdatesRepoVersion(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	repo := &Repo{Name: "app", URL: "git@x/app.git", FixturePath: "app"}
	if err := st.CreateRepo(ctx, repo); err != nil {
		t.Fatalf("create repo: %v", err)
	}

	id1, err := st.RecordHistory(ctx, &ReleaseHistory{RepoID: repo.ID, Version: "v1"})
	if err != nil {
		t.Fatalf("record 1: %v", err)
	}
	id2, err := st.RecordHistory(ctx, &ReleaseHistory{RepoID: repo.ID, Version: "v2"})
	if err != nil {
		t.Fatalf("record 2: %v", err)
	}

	got, _ := st.GetRepo(ctx, repo.ID)
	if got.CurrentVersion != "v2" || got.CurrentHistoryID != id2 {
		t.Fatalf("repo not updated: %+v", got)
	}
	h1, _ := st.GetHistory(ctx, id1)
	h2, _ := st.GetHistory(ctx, id2)
	if h1.IsCurrent || !h2.IsCurrent {
		t.Fatalf("is_current flags wrong: h1=%v h2=%v", h1.IsCurrent, h2.IsCurrent)
	}
}

func TestClaimNextQueuedJob(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	j := &Job{Type: "release", Status: "queued"}
	if err := st.CreateJob(ctx, j); err != nil {
		t.Fatalf("create job: %v", err)
	}

	claimed, err := st.ClaimNextQueuedJob(ctx)
	if err != nil {
		t.Fatalf("claim: %v", err)
	}
	if claimed == nil || claimed.ID != j.ID || claimed.Status != "running" {
		t.Fatalf("unexpected claim: %+v", claimed)
	}
	// nothing left to claim
	again, err := st.ClaimNextQueuedJob(ctx)
	if err != nil {
		t.Fatalf("claim 2: %v", err)
	}
	if again != nil {
		t.Fatalf("want nil, got %+v", again)
	}
}

func TestJobLogsSeqAndBackfill(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	j := &Job{Type: "scan", Status: "queued"}
	_ = st.CreateJob(ctx, j)
	for i := int64(1); i <= 3; i++ {
		if _, err := st.AppendJobLog(ctx, j.ID, i, "info", "step", "line"); err != nil {
			t.Fatalf("append %d: %v", i, err)
		}
	}
	// duplicate seq must fail (UNIQUE)
	if _, err := st.AppendJobLog(ctx, j.ID, 2, "info", "step", "dup"); err == nil {
		t.Fatal("want UNIQUE violation for dup seq")
	}
	logs, err := st.ListJobLogs(ctx, j.ID, 1, 0)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if len(logs) != 2 || logs[0].Seq != 2 || logs[1].Seq != 3 {
		t.Fatalf("backfill wrong: %+v", logs)
	}
	max, _ := st.MaxJobLogSeq(ctx, j.ID)
	if max != 3 {
		t.Fatalf("max seq want 3, got %d", max)
	}
}

func TestConfigVersioning(t *testing.T) {
	st := testStore(t)
	ctx := context.Background()

	sv := &Server{Name: "s1", Host: "h", Environment: "dev"}
	_ = st.CreateServer(ctx, sv)
	cf, err := st.UpsertConfigFile(ctx, sv.ID, "config/app.yaml", "yaml")
	if err != nil {
		t.Fatalf("upsert: %v", err)
	}
	v1, err := st.CreateConfigVersion(ctx, &ConfigVersion{ConfigFileID: cf.ID, Content: "a: 1"})
	if err != nil {
		t.Fatalf("v1: %v", err)
	}
	v2, err := st.CreateConfigVersion(ctx, &ConfigVersion{ConfigFileID: cf.ID, Content: "a: 2"})
	if err != nil {
		t.Fatalf("v2: %v", err)
	}
	if v1.VersionNo != 1 || v2.VersionNo != 2 {
		t.Fatalf("version numbers wrong: %d %d", v1.VersionNo, v2.VersionNo)
	}
	cur, err := st.GetCurrentConfigVersion(ctx, cf.ID)
	if err != nil || cur.ID != v2.ID {
		t.Fatalf("current wrong: %+v err=%v", cur, err)
	}
	// upsert returns the same file
	cf2, _ := st.UpsertConfigFile(ctx, sv.ID, "config/app.yaml", "yaml")
	if cf2.ID != cf.ID {
		t.Fatalf("upsert created a duplicate: %s vs %s", cf2.ID, cf.ID)
	}
}
