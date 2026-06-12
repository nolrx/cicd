package engine

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"igame.github.com/cicd/server/internal/store"
	"igame.github.com/cicd/server/internal/ws"
)

func testEnv(t *testing.T) (*store.Store, *Engine, string) {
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
	fixtures := filepath.Join(dir, "fixtures")
	runtime := filepath.Join(dir, "runtime")
	if err := store.EnsureFixtures(fixtures); err != nil {
		t.Fatalf("fixtures: %v", err)
	}
	eng := New(st, ws.NewHub(), fixtures, runtime, 1, 0) // stepDelay=0 for speed
	return st, eng, dir
}

// runJob enqueues a prepared job and waits for it to reach a terminal state.
func runJob(t *testing.T, st *store.Store, eng *Engine, job *store.Job) *store.Job {
	t.Helper()
	ctx := context.Background()
	job.Status = "created"
	if err := st.CreateJob(ctx, job); err != nil {
		t.Fatalf("create job: %v", err)
	}
	if err := eng.Prepare(ctx, job, "queued"); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	claimed, err := st.ClaimNextQueuedJob(ctx)
	if err != nil || claimed == nil {
		t.Fatalf("claim: %v %v", claimed, err)
	}
	eng.run(claimed)
	got, err := st.GetJobWithSteps(ctx, job.ID)
	if err != nil {
		t.Fatalf("get job: %v", err)
	}
	return got
}

func TestScanJobSuccess(t *testing.T) {
	st, eng, _ := testEnv(t)
	ctx := context.Background()

	repo := &store.Repo{Name: "shop-web", URL: "git@x/shop-web.git", FixturePath: "shop-web"}
	if err := st.CreateRepo(ctx, repo); err != nil {
		t.Fatalf("repo: %v", err)
	}
	job := runJob(t, st, eng, &store.Job{Type: "scan", RepoID: repo.ID, Status: "queued"})

	if job.Status != "success" {
		t.Fatalf("scan status = %s (%s)", job.Status, job.ErrorReason)
	}
	res, err := st.LatestScanResult(ctx, repo.ID)
	if err != nil {
		t.Fatalf("scan result: %v", err)
	}
	if res.ProjectType != "node" || res.BuildCommand != "npm run build" || res.Branch != "main" || res.CommitSHA == "" {
		t.Fatalf("unexpected scan result: %+v", res)
	}
	got, _ := st.GetRepo(ctx, repo.ID)
	if got.ProjectType != "node" || got.ScanStatus != "success" {
		t.Fatalf("repo not updated: %+v", got)
	}
}

func TestScanJobFailsOnMissingFixture(t *testing.T) {
	st, eng, _ := testEnv(t)
	ctx := context.Background()

	repo := &store.Repo{Name: "ghost", URL: "git@x/ghost.git", FixturePath: "no-such-dir"}
	_ = st.CreateRepo(ctx, repo)
	job := runJob(t, st, eng, &store.Job{Type: "scan", RepoID: repo.ID, Status: "queued"})

	if job.Status != "failed" {
		t.Fatalf("want failed, got %s", job.Status)
	}
	got, _ := st.GetRepo(ctx, repo.ID)
	if got.ScanStatus != "failed" {
		t.Fatalf("repo scan status = %s", got.ScanStatus)
	}
	res, err := st.LatestScanResult(ctx, repo.ID)
	if err != nil || res.Status != "failed" || res.ErrorReason == "" {
		t.Fatalf("failed scan result missing: %+v err=%v", res, err)
	}
	// later steps must be skipped
	skipped := 0
	for _, s := range job.Steps {
		if s.Status == "skipped" {
			skipped++
		}
	}
	if skipped == 0 {
		t.Fatal("want skipped steps after failure")
	}
}

func TestReleaseSuccessRecordsHistory(t *testing.T) {
	st, eng, _ := testEnv(t)
	ctx := context.Background()

	sv := &store.Server{Name: "prod-web-01", Host: "h", Environment: "prod", MockOutcome: "success"}
	_ = st.CreateServer(ctx, sv)
	repo := &store.Repo{Name: "billing-svc", URL: "git@x/billing.git", FixturePath: "billing-svc",
		ProjectType: "go", BuildCommand: "go build ./..."}
	_ = st.CreateRepo(ctx, repo)

	job := runJob(t, st, eng, &store.Job{Type: "release", RepoID: repo.ID, ServerID: sv.ID,
		Environment: "prod", Status: "queued", ProdConfirmed: true})

	if job.Status != "success" {
		t.Fatalf("release status = %s (%s)", job.Status, job.ErrorReason)
	}
	hist, _ := st.ListHistory(ctx, repo.ID)
	if len(hist) != 1 || !hist[0].IsCurrent {
		t.Fatalf("history wrong: %+v", hist)
	}
	got, _ := st.GetRepo(ctx, repo.ID)
	if got.CurrentVersion != hist[0].Version {
		t.Fatalf("current version mismatch: repo=%s hist=%s", got.CurrentVersion, hist[0].Version)
	}
	// logs were emitted with monotonic seq
	logs, _ := st.ListJobLogs(ctx, job.ID, 0, 0)
	if len(logs) == 0 {
		t.Fatal("no job logs")
	}
	for i := 1; i < len(logs); i++ {
		if logs[i].Seq <= logs[i-1].Seq {
			t.Fatalf("non-monotonic seq at %d", i)
		}
	}
}

func TestReleaseFailsOnUnreachableServer(t *testing.T) {
	st, eng, _ := testEnv(t)
	ctx := context.Background()

	sv := &store.Server{Name: "staging-api-02", Host: "h", Environment: "staging", MockOutcome: "timeout"}
	_ = st.CreateServer(ctx, sv)
	repo := &store.Repo{Name: "shop-web", URL: "git@x/shop.git", FixturePath: "shop-web"}
	_ = st.CreateRepo(ctx, repo)

	job := runJob(t, st, eng, &store.Job{Type: "release", RepoID: repo.ID, ServerID: sv.ID,
		Environment: "staging", Status: "queued"})

	if job.Status != "failed" {
		t.Fatalf("want failed, got %s", job.Status)
	}
	// no history must be written on failure
	hist, _ := st.ListHistory(ctx, repo.ID)
	if len(hist) != 0 {
		t.Fatalf("history written on failure: %+v", hist)
	}
	got, _ := st.GetRepo(ctx, repo.ID)
	if got.CurrentVersion != "" {
		t.Fatalf("version changed on failure: %s", got.CurrentVersion)
	}
}

func TestRollbackRestoresVersion(t *testing.T) {
	st, eng, _ := testEnv(t)
	ctx := context.Background()

	sv := &store.Server{Name: "prod-web-01", Host: "h", Environment: "prod", MockOutcome: "success"}
	_ = st.CreateServer(ctx, sv)
	repo := &store.Repo{Name: "app", URL: "git@x/app.git", FixturePath: "billing-svc"}
	_ = st.CreateRepo(ctx, repo)
	oldID, _ := st.RecordHistory(ctx, &store.ReleaseHistory{RepoID: repo.ID, ServerID: sv.ID, Version: "v1.0.0", CommitSHA: "abc1234"})
	_, _ = st.RecordHistory(ctx, &store.ReleaseHistory{RepoID: repo.ID, ServerID: sv.ID, Version: "v2.0.0", CommitSHA: "def5678"})

	job := runJob(t, st, eng, &store.Job{Type: "rollback", RepoID: repo.ID, ServerID: sv.ID,
		Environment: "prod", Status: "queued", RollbackHistoryID: oldID, TargetVersion: "v1.0.0", ProdConfirmed: true})

	if job.Status != "success" {
		t.Fatalf("rollback status = %s (%s)", job.Status, job.ErrorReason)
	}
	got, _ := st.GetRepo(ctx, repo.ID)
	if got.CurrentVersion != "v1.0.0" {
		t.Fatalf("version not restored: %s", got.CurrentVersion)
	}
}

func TestRecoveryFailsRunningJobs(t *testing.T) {
	st, _, dir := testEnv(t)
	ctx := context.Background()

	repo := &store.Repo{Name: "app", URL: "u", FixturePath: "shop-web"}
	_ = st.CreateRepo(ctx, repo)
	// a release job left running (simulating a crash)
	j1 := &store.Job{Type: "release", RepoID: repo.ID, Status: "running"}
	_ = st.CreateJob(ctx, j1)
	_ = st.InsertSteps(ctx, j1.ID, []string{"a", "b"})
	// a scan job left running -> should be re-queued
	j2 := &store.Job{Type: "scan", RepoID: repo.ID, Status: "running"}
	_ = st.CreateJob(ctx, j2)

	eng2 := New(st, ws.NewHub(), filepath.Join(dir, "fixtures"), filepath.Join(dir, "runtime"), 1, 0)
	eng2.recoverOnBoot(ctx)

	g1, _ := st.GetJob(ctx, j1.ID)
	if g1.Status != "failed" || g1.ErrorReason == "" {
		t.Fatalf("running release not failed on boot: %+v", g1)
	}
	g2, _ := st.GetJob(ctx, j2.ID)
	if g2.Status != "queued" {
		t.Fatalf("running scan not requeued: %s", g2.Status)
	}
}

func TestSyncDirCreatesReleaseDir(t *testing.T) {
	st, eng, dir := testEnv(t)
	ctx := context.Background()

	sv := &store.Server{Name: "dev-box", Host: "h", Environment: "dev", MockOutcome: "success"}
	_ = st.CreateServer(ctx, sv)
	repo := &store.Repo{Name: "app", URL: "u", FixturePath: "shop-web"}
	_ = st.CreateRepo(ctx, repo)

	job := runJob(t, st, eng, &store.Job{Type: "release", RepoID: repo.ID, ServerID: sv.ID,
		Environment: "dev", Status: "queued"})
	if job.Status != "success" {
		t.Fatalf("release failed: %s", job.ErrorReason)
	}
	// the sync_dir step writes a real directory under runtime/servers/{id}/releases/
	releases := filepath.Join(dir, "runtime", "servers", sv.ID, "releases")
	entries, err := os.ReadDir(releases)
	if err != nil || len(entries) == 0 {
		t.Fatalf("release dir not created: %v", err)
	}
}

