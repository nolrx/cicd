package engine

import (
	"context"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"igame.github.com/cicd/server/internal/remote"
	"igame.github.com/cicd/server/internal/store"
)

// fakeConn implements remote.Conn, recording commands and uploads. Commands
// matched in failOn return exit code 1.
type fakeConn struct {
	mu      sync.Mutex
	cmds    []string
	uploads []string
	failOn  string
	current string // simulated readlink result
}

func (c *fakeConn) Run(_ context.Context, cmd string, opts remote.RunOpts) (remote.Result, error) {
	c.mu.Lock()
	c.cmds = append(c.cmds, cmd)
	failOn, current := c.failOn, c.current
	c.mu.Unlock()
	if strings.HasPrefix(cmd, "readlink ") {
		if current == "" {
			return remote.Result{ExitCode: 1}, nil
		}
		return remote.Result{ExitCode: 0, Stdout: current + "\n"}, nil
	}
	if strings.HasPrefix(cmd, "test -d ") {
		return remote.Result{ExitCode: 1}, nil // release dir never pre-exists
	}
	if failOn != "" && strings.Contains(cmd, failOn) {
		return remote.Result{ExitCode: 1, Stderr: "simulated failure"}, nil
	}
	if opts.OnLine != nil {
		opts.OnLine("stdout", "$ "+cmd)
	}
	return remote.Result{ExitCode: 0}, nil
}

func (c *fakeConn) Upload(_ context.Context, local, remotePath string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.uploads = append(c.uploads, local+" -> "+remotePath)
	return nil
}

func (c *fakeConn) Shell(context.Context, remote.PtyConfig) (io.ReadWriteCloser, error) {
	return nil, nil
}
func (c *fakeConn) Close() error { return nil }

func (c *fakeConn) has(sub string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	for _, cmd := range c.cmds {
		if strings.Contains(cmd, sub) {
			return true
		}
	}
	return false
}

type fakeDialer struct{ conn *fakeConn }

func (d fakeDialer) Dial(context.Context, *store.Server, *store.SSHKey) (remote.Conn, error) {
	return d.conn, nil
}

// localGitRepo builds a one-commit repo usable as a clone URL.
func localGitRepo(t *testing.T) string {
	t.Helper()
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	dir := t.TempDir()
	run := func(args ...string) {
		t.Helper()
		cmd := exec.Command("git", args...)
		cmd.Dir = dir
		cmd.Env = append(os.Environ(),
			"GIT_AUTHOR_NAME=t", "GIT_AUTHOR_EMAIL=t@t",
			"GIT_COMMITTER_NAME=t", "GIT_COMMITTER_EMAIL=t@t")
		if out, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("git %v: %v\n%s", args, err, out)
		}
	}
	run("init", "-b", "main")
	if err := os.WriteFile(filepath.Join(dir, "main.txt"), []byte("hello\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")
	return dir
}

// realEnv wires an engine whose ssh dialer is the fake conn.
func realEnv(t *testing.T, conn *fakeConn) (*store.Store, *Engine, *store.Server, *store.Repo) {
	t.Helper()
	st, eng, _ := testEnv(t)
	eng.remote.SSH = fakeDialer{conn: conn}
	ctx := context.Background()

	sv := &store.Server{Name: "real-01", Host: "10.0.0.5", Environment: "prod",
		Driver: "ssh", Username: "deploy", MockOutcome: "success"}
	if err := st.CreateServer(ctx, sv); err != nil {
		t.Fatal(err)
	}
	repo := &store.Repo{Name: "app", URL: localGitRepo(t), DefaultBranch: "main",
		ProjectType: "generic", BuildCommand: "echo building > built.txt"}
	if err := st.CreateRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	return st, eng, sv, repo
}

func deployCfg(t *testing.T, st *store.Store, repoID, serverID, healthURL string) {
	t.Helper()
	cfg := &store.DeployConfig{RepoID: repoID, ServerID: serverID,
		DeployPath: "/srv/app", RestartCommand: "sudo systemctl restart app",
		HealthCheckURL: healthURL, KeepReleases: 3}
	if err := st.UpsertDeployConfig(context.Background(), cfg); err != nil {
		t.Fatal(err)
	}
}

func TestRealReleaseEndToEnd(t *testing.T) {
	conn := &fakeConn{}
	st, eng, sv, repo := realEnv(t, conn)
	ctx := context.Background()

	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer health.Close()
	deployCfg(t, st, repo.ID, sv.ID, health.URL)

	job := runJob(t, st, eng, &store.Job{Type: "release", RepoID: repo.ID, ServerID: sv.ID,
		Environment: "prod", Status: "queued", ProdConfirmed: true})
	if job.Status != "success" {
		t.Fatalf("release status = %s (%s)", job.Status, job.ErrorReason)
	}

	// real commit recorded (7-hex, not the mock randSHA path is hard to
	// distinguish — verify against the actual git HEAD instead)
	out, err := exec.Command("git", "-C", repo.URL, "rev-parse", "HEAD").Output()
	if err != nil {
		t.Fatal(err)
	}
	wantCommit := strings.TrimSpace(string(out))[:7]
	hist, _ := st.ListHistory(ctx, repo.ID)
	if len(hist) != 1 || hist[0].CommitSHA != wantCommit {
		t.Fatalf("history commit = %+v, want %s", hist, wantCommit)
	}

	// build ran for real and the artifact was packaged + uploaded
	if _, err := os.Stat(eng.builds.ArtifactPath(repo.ID, hist[0].Version)); err != nil {
		t.Fatalf("artifact missing: %v", err)
	}
	conn.mu.Lock()
	uploads := len(conn.uploads)
	conn.mu.Unlock()
	if uploads != 1 {
		t.Fatalf("want 1 upload, got %d", uploads)
	}

	// remote orchestration: unpack, atomic switch, restart, prune
	for _, want := range []string{"tar -xzf", "ln -sfn", "sudo systemctl restart app", "head -n -3"} {
		if !conn.has(want) {
			t.Fatalf("remote command missing %q; got %v", want, conn.cmds)
		}
	}
}

func TestRealReleaseAutoRollbackOnFailedHealthCheck(t *testing.T) {
	healthBackoff = time.Millisecond
	t.Cleanup(func() { healthBackoff = 500 * time.Millisecond })

	conn := &fakeConn{current: "releases/rel-old"}
	st, eng, sv, repo := realEnv(t, conn)

	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer health.Close()
	deployCfg(t, st, repo.ID, sv.ID, health.URL)

	job := runJob(t, st, eng, &store.Job{Type: "release", RepoID: repo.ID, ServerID: sv.ID,
		Environment: "prod", Status: "queued", ProdConfirmed: true})
	if job.Status != "failed" {
		t.Fatalf("want failed, got %s", job.Status)
	}
	if !strings.Contains(job.ErrorReason, "自动回退") {
		t.Fatalf("error should mention auto rollback: %s", job.ErrorReason)
	}
	// the symlink was switched back to the previous release
	if !conn.has("ln -sfn 'releases/rel-old' current") {
		t.Fatalf("rollback symlink switch missing; got %v", conn.cmds)
	}
	// failed release must not write history
	hist, _ := st.ListHistory(context.Background(), repo.ID)
	if len(hist) != 0 {
		t.Fatalf("history written on failure: %+v", hist)
	}
}

func TestRealReleaseFailsWithoutDeployConfig(t *testing.T) {
	conn := &fakeConn{}
	st, eng, sv, repo := realEnv(t, conn)

	job := runJob(t, st, eng, &store.Job{Type: "release", RepoID: repo.ID, ServerID: sv.ID,
		Environment: "prod", Status: "queued", ProdConfirmed: true})
	if job.Status != "failed" || !strings.Contains(job.ErrorReason, "部署") {
		t.Fatalf("want deploy-config failure, got %s (%s)", job.Status, job.ErrorReason)
	}
}

func TestRealRollbackReusesRemoteRelease(t *testing.T) {
	conn := &fakeConn{current: "releases/rel-new"}
	st, eng, sv, repo := realEnv(t, conn)
	ctx := context.Background()

	health := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.WriteHeader(http.StatusOK)
	}))
	defer health.Close()
	deployCfg(t, st, repo.ID, sv.ID, health.URL)

	oldID, _ := st.RecordHistory(ctx, &store.ReleaseHistory{RepoID: repo.ID, ServerID: sv.ID,
		Version: "rel-old", CommitSHA: "abc1234"})
	_, _ = st.RecordHistory(ctx, &store.ReleaseHistory{RepoID: repo.ID, ServerID: sv.ID,
		Version: "rel-new", CommitSHA: "def5678"})

	// pretend the old release dir still exists on the target: swap in a conn
	// whose `test -d` succeeds
	eng.remote.SSH = reuseDialer{conn: &reuseConn{fakeConn: conn}}

	job := runJob(t, st, eng, &store.Job{Type: "rollback", RepoID: repo.ID, ServerID: sv.ID,
		Environment: "prod", Status: "queued", RollbackHistoryID: oldID, TargetVersion: "rel-old",
		ProdConfirmed: true})
	if job.Status != "success" {
		t.Fatalf("rollback status = %s (%s)", job.Status, job.ErrorReason)
	}
	// no upload happened (release dir reused), but symlink + restart did
	conn.mu.Lock()
	uploads := len(conn.uploads)
	conn.mu.Unlock()
	if uploads != 0 {
		t.Fatalf("rollback should not re-upload, got %d", uploads)
	}
	if !conn.has("ln -sfn 'releases/rel-old' current") || !conn.has("sudo systemctl restart app") {
		t.Fatalf("rollback remote commands missing: %v", conn.cmds)
	}
	got, _ := st.GetRepo(ctx, repo.ID)
	if got.CurrentVersion != "rel-old" {
		t.Fatalf("version not restored: %s", got.CurrentVersion)
	}
}

// reuseConn wraps fakeConn making `test -d` succeed (remote release present).
type reuseConn struct{ *fakeConn }

func (c *reuseConn) Run(ctx context.Context, cmd string, opts remote.RunOpts) (remote.Result, error) {
	if strings.HasPrefix(cmd, "test -d ") {
		c.mu.Lock()
		c.cmds = append(c.cmds, cmd)
		c.mu.Unlock()
		return remote.Result{ExitCode: 0}, nil
	}
	return c.fakeConn.Run(ctx, cmd, opts)
}

type reuseDialer struct{ conn *reuseConn }

func (d reuseDialer) Dial(context.Context, *store.Server, *store.SSHKey) (remote.Conn, error) {
	return d.conn, nil
}

func TestScanRealGitRepo(t *testing.T) {
	st, eng, _ := testEnv(t)
	ctx := context.Background()

	// no fixture on disk + a real local git URL -> clone path with real git info
	repo := &store.Repo{Name: "real-scan", URL: localGitRepo(t), DefaultBranch: "main", FixturePath: ""}
	if err := st.CreateRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	job := runJob(t, st, eng, &store.Job{Type: "scan", RepoID: repo.ID, Status: "queued"})
	if job.Status != "success" {
		t.Fatalf("scan status = %s (%s)", job.Status, job.ErrorReason)
	}
	res, err := st.LatestScanResult(ctx, repo.ID)
	if err != nil {
		t.Fatal(err)
	}
	out, _ := exec.Command("git", "-C", repo.URL, "rev-parse", "--short=7", "HEAD").Output()
	wantSHA := strings.TrimSpace(string(out))
	if res.CommitSHA != wantSHA || res.Branch != "main" || res.CommitMsg != "init" {
		t.Fatalf("scan should carry real git info: %+v (want sha %s)", res, wantSHA)
	}
}
