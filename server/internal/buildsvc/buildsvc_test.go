package buildsvc

import (
	"archive/tar"
	"compress/gzip"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"igame.github.com/cicd/server/internal/store"
)

// gitRepo creates a local bare-ish git repo with one commit and returns its path.
func gitRepo(t *testing.T) string {
	t.Helper()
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
	if err := os.WriteFile(filepath.Join(dir, "app.txt"), []byte("v1\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	run("add", ".")
	run("commit", "-m", "init")
	return dir
}

func TestSyncBuildPackage(t *testing.T) {
	if _, err := exec.LookPath("git"); err != nil {
		t.Skip("git not installed")
	}
	src := gitRepo(t)
	svc := New(filepath.Join(t.TempDir(), "workspace"))
	repo := &store.Repo{ID: "r1", URL: src, DefaultBranch: "main"}

	unlock := svc.Lock(repo.ID)
	defer unlock()

	var lines []string
	commit, err := svc.Sync(context.Background(), repo, "main", func(_, l string) { lines = append(lines, l) })
	if err != nil {
		t.Fatalf("sync: %v", err)
	}
	if len(commit) != 40 {
		t.Fatalf("commit not a full sha: %q", commit)
	}

	// build step writes an output file, proving real command execution
	if err := svc.Run(context.Background(), repo.ID, "echo built > out.txt", nil); err != nil {
		t.Fatalf("run: %v", err)
	}
	if _, err := os.Stat(filepath.Join(svc.SrcDir(repo.ID), "out.txt")); err != nil {
		t.Fatalf("build output missing: %v", err)
	}

	// failing command surfaces stderr tail
	err = svc.Run(context.Background(), repo.ID, "echo boom >&2; exit 3", nil)
	if err == nil || !strings.Contains(err.Error(), "boom") {
		t.Fatalf("want stderr tail in error, got: %v", err)
	}

	// package excludes .git and includes the tree
	artifact, err := svc.Package(repo.ID, "rel-test")
	if err != nil {
		t.Fatalf("package: %v", err)
	}
	names := tarNames(t, artifact)
	if !names["app.txt"] || !names["out.txt"] {
		t.Fatalf("artifact missing files: %v", names)
	}
	for n := range names {
		if strings.HasPrefix(n, ".git") {
			t.Fatalf(".git leaked into artifact: %s", n)
		}
	}

	// second sync goes down the fetch path
	if _, err := svc.Sync(context.Background(), repo, "main", nil); err != nil {
		t.Fatalf("re-sync: %v", err)
	}
}

func tarNames(t *testing.T, p string) map[string]bool {
	t.Helper()
	f, err := os.Open(p)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	gz, err := gzip.NewReader(f)
	if err != nil {
		t.Fatal(err)
	}
	tr := tar.NewReader(gz)
	out := map[string]bool{}
	for {
		hdr, err := tr.Next()
		if err == io.EOF {
			break
		}
		if err != nil {
			t.Fatal(err)
		}
		out[hdr.Name] = true
	}
	return out
}
