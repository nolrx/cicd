package scheduler

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"igame.github.com/cicd/server/internal/engine"
	"igame.github.com/cicd/server/internal/store"
	"igame.github.com/cicd/server/internal/ws"
)

func gitRepo(t *testing.T) string {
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
	if err := os.WriteFile(filepath.Join(dir, "f.txt"), []byte("x\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")
	return dir
}

func testEnv(t *testing.T) (*store.Store, *engine.Engine) {
	t.Helper()
	dir := t.TempDir()
	st, err := store.Open(filepath.Join(dir, "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = st.Close() })
	if err := st.Migrate(); err != nil {
		t.Fatal(err)
	}
	eng := engine.New(st, ws.NewHub(), filepath.Join(dir, "fx"), filepath.Join(dir, "rt"), 1, 0)
	return st, eng
}

func TestRemoteHeadResolvesRealCommit(t *testing.T) {
	repoDir := gitRepo(t)
	sha, err := RemoteHead(context.Background(), repoDir, "main")
	if err != nil {
		t.Fatalf("RemoteHead: %v", err)
	}
	out, _ := exec.Command("git", "-C", repoDir, "rev-parse", "--short=7", "HEAD").Output()
	if want := strings.TrimSpace(string(out)); sha != want {
		t.Fatalf("sha = %q, want %q", sha, want)
	}
	// absent branch -> empty, no error
	sha, err = RemoteHead(context.Background(), repoDir, "nope")
	if err != nil || sha != "" {
		t.Fatalf("absent branch: %q %v", sha, err)
	}
}

func TestTriggerAutoUpdateCreatesAndGuards(t *testing.T) {
	st, eng := testEnv(t)
	ctx := context.Background()

	sv := &store.Server{Name: "s1", Host: "h", Environment: "staging", MockOutcome: "success"}
	if err := st.CreateServer(ctx, sv); err != nil {
		t.Fatal(err)
	}
	repo := &store.Repo{Name: "app", URL: "u", FixturePath: "shop-web"}
	if err := st.CreateRepo(ctx, repo); err != nil {
		t.Fatal(err)
	}
	p := &store.AutoUpdatePolicy{RepoID: repo.ID, ServerID: sv.ID, IsEnabled: true,
		Branch: "main", RequiresApproval: true}
	if err := st.UpsertPolicy(ctx, p); err != nil {
		t.Fatal(err)
	}

	job, err := TriggerAutoUpdate(ctx, st, eng, repo, p, "abc1234", "poll")
	if err != nil {
		t.Fatalf("trigger: %v", err)
	}
	if job == nil || job.Trigger != "poll" || job.Status != "pending_approval" {
		t.Fatalf("job wrong: %+v", job)
	}
	got, _ := st.GetPolicy(ctx, repo.ID)
	if got.LastCommitSHA != "abc1234" {
		t.Fatalf("last sha not recorded: %q", got.LastCommitSHA)
	}

	// concurrency guard: a pending auto_update blocks a second trigger
	job2, err := TriggerAutoUpdate(ctx, st, eng, repo, got, "def5678", "poll")
	if err != nil || job2 != nil {
		t.Fatalf("guard failed: %+v %v", job2, err)
	}
}
