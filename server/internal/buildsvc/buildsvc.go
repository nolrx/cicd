// Package buildsvc performs real local builds for ssh-driver releases: it
// clones/fetches the repository into a per-repo workspace, runs the build
// command with live line streaming, and packages the result as a versioned
// tar.gz artifact ready for SFTP upload. Mock-driver jobs never touch this
// package.
package buildsvc

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"fmt"
	"io"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"igame.github.com/cicd/server/internal/store"
)

const (
	gitTimeout   = 5 * time.Minute
	buildTimeout = 15 * time.Minute
)

// LineFn receives one line of live command output ("stdout"/"stderr").
type LineFn func(stream, line string)

// Service owns the build workspace (data/workspace/{repoId}/...). One build per
// repo runs at a time; concurrent requests for the same repo queue on a mutex.
type Service struct {
	root string

	mu    sync.Mutex
	locks map[string]*sync.Mutex // repoID -> build lock
}

// New creates the service rooted at dir (e.g. data/workspace).
func New(dir string) *Service {
	return &Service{root: dir, locks: map[string]*sync.Mutex{}}
}

func (s *Service) repoLock(repoID string) *sync.Mutex {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.locks[repoID] == nil {
		s.locks[repoID] = &sync.Mutex{}
	}
	return s.locks[repoID]
}

// SrcDir is the working tree for a repo.
func (s *Service) SrcDir(repoID string) string { return filepath.Join(s.root, repoID, "src") }

// ArtifactPath is where a packaged version is archived.
func (s *Service) ArtifactPath(repoID, version string) string {
	return filepath.Join(s.root, repoID, "artifacts", version+".tar.gz")
}

// Lock acquires the per-repo build lock. Call the returned func to release.
func (s *Service) Lock(repoID string) func() {
	l := s.repoLock(repoID)
	l.Lock()
	return l.Unlock
}

// Sync clones (first time) or fetches the repo and checks out branch, returning
// the resolved HEAD commit SHA. Caller must hold the repo lock.
func (s *Service) Sync(ctx context.Context, repo *store.Repo, branch string, onLine LineFn) (string, error) {
	src := s.SrcDir(repo.ID)
	if branch == "" {
		branch = repo.DefaultBranch
	}
	if branch == "" {
		branch = "main"
	}

	if _, err := os.Stat(filepath.Join(src, ".git")); err != nil {
		if err := os.MkdirAll(filepath.Dir(src), 0o755); err != nil {
			return "", err
		}
		if _, err := s.git(ctx, filepath.Dir(src), onLine, "clone", "--branch", branch, repo.URL, "src"); err != nil {
			// 分支可能不存在：退回默认 clone 再 checkout
			if _, err2 := s.git(ctx, filepath.Dir(src), onLine, "clone", repo.URL, "src"); err2 != nil {
				return "", fmt.Errorf("git clone 失败: %w", err)
			}
		}
	} else {
		if _, err := s.git(ctx, src, onLine, "fetch", "--prune", "origin"); err != nil {
			return "", fmt.Errorf("git fetch 失败: %w", err)
		}
	}
	if _, err := s.git(ctx, src, onLine, "checkout", branch); err != nil {
		return "", fmt.Errorf("git checkout %s 失败: %w", branch, err)
	}
	// fast-forward to the remote tip when it exists (fresh clones are already there).
	_, _ = s.git(ctx, src, onLine, "reset", "--hard", "origin/"+branch)

	out, err := s.git(ctx, src, nil, "rev-parse", "HEAD")
	if err != nil {
		return "", fmt.Errorf("git rev-parse 失败: %w", err)
	}
	return strings.TrimSpace(out), nil
}

// Checkout switches the working tree to a specific commit (rollback re-package).
func (s *Service) Checkout(ctx context.Context, repoID, commit string, onLine LineFn) error {
	if _, err := s.git(ctx, s.SrcDir(repoID), onLine, "checkout", "--detach", commit); err != nil {
		return fmt.Errorf("git checkout %s 失败: %w", commit, err)
	}
	return nil
}

// Run executes a shell command inside the repo src dir with live streaming.
// A non-zero exit code is returned as an error containing the tail of stderr.
func (s *Service) Run(ctx context.Context, repoID, command string, onLine LineFn) error {
	if strings.TrimSpace(command) == "" {
		return nil
	}
	ctx, cancel := context.WithTimeout(ctx, buildTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "sh", "-c", command)
	cmd.Dir = s.SrcDir(repoID)
	cmd.Env = append(os.Environ(), "CI=true")
	return streamCmd(cmd, onLine)
}

// Package writes src (minus .git) into the artifact tar.gz for version and
// returns the artifact path.
func (s *Service) Package(repoID, version string) (string, error) {
	src := s.SrcDir(repoID)
	out := s.ArtifactPath(repoID, version)
	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return "", err
	}
	f, err := os.Create(out)
	if err != nil {
		return "", err
	}
	defer f.Close()
	gw := gzip.NewWriter(f)
	tw := tar.NewWriter(gw)

	err = filepath.WalkDir(src, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(src, p)
		if err != nil {
			return err
		}
		if rel == "." {
			return nil
		}
		if d.IsDir() && d.Name() == ".git" {
			return filepath.SkipDir
		}
		info, err := d.Info()
		if err != nil {
			return err
		}
		hdr, err := tar.FileInfoHeader(info, "")
		if err != nil {
			return err
		}
		hdr.Name = filepath.ToSlash(rel)
		if err := tw.WriteHeader(hdr); err != nil {
			return err
		}
		if d.IsDir() {
			return nil
		}
		src, err := os.Open(p)
		if err != nil {
			return err
		}
		defer src.Close()
		_, err = io.Copy(tw, src)
		return err
	})
	if err != nil {
		return "", err
	}
	if err := tw.Close(); err != nil {
		return "", err
	}
	if err := gw.Close(); err != nil {
		return "", err
	}
	return out, f.Close()
}

// GitInfo reads the current branch, short commit sha, and subject line from
// the repo working tree.
func (s *Service) GitInfo(ctx context.Context, repoID string) (branch, sha, msg string, err error) {
	src := s.SrcDir(repoID)
	if branch, err = s.git(ctx, src, nil, "rev-parse", "--abbrev-ref", "HEAD"); err != nil {
		return "", "", "", err
	}
	if sha, err = s.git(ctx, src, nil, "rev-parse", "--short=7", "HEAD"); err != nil {
		return "", "", "", err
	}
	if msg, err = s.git(ctx, src, nil, "log", "-1", "--pretty=%s"); err != nil {
		return "", "", "", err
	}
	return strings.TrimSpace(branch), strings.TrimSpace(sha), strings.TrimSpace(msg), nil
}

// git runs a git subcommand with a bounded timeout.
func (s *Service) git(ctx context.Context, dir string, onLine LineFn, args ...string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, gitTimeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", args...)
	cmd.Dir = dir
	// 禁止任何交互式凭证提示挂住引擎
	cmd.Env = append(os.Environ(), "GIT_TERMINAL_PROMPT=0")
	var out strings.Builder
	err := streamCmd(cmd, func(stream, line string) {
		out.WriteString(line)
		out.WriteByte('\n')
		if onLine != nil {
			onLine(stream, line)
		}
	})
	return out.String(), err
}

// streamCmd runs cmd, forwarding each output line, and converts non-zero exits
// into errors carrying the last stderr lines.
func streamCmd(cmd *exec.Cmd, onLine LineFn) error {
	var lastErr []string
	var mu sync.Mutex
	var wg sync.WaitGroup

	pipe := func(r io.Reader, stream string) {
		defer wg.Done()
		sc := bufio.NewScanner(r)
		sc.Buffer(make([]byte, 0, 64*1024), 1024*1024)
		for sc.Scan() {
			line := sc.Text()
			if stream == "stderr" {
				mu.Lock()
				lastErr = append(lastErr, line)
				if len(lastErr) > 5 {
					lastErr = lastErr[1:]
				}
				mu.Unlock()
			}
			if onLine != nil {
				onLine(stream, line)
			}
		}
	}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		return err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		return err
	}
	if err := cmd.Start(); err != nil {
		return err
	}
	wg.Add(2)
	go pipe(stdout, "stdout")
	go pipe(stderr, "stderr")
	wg.Wait()
	if err := cmd.Wait(); err != nil {
		mu.Lock()
		tail := strings.Join(lastErr, " | ")
		mu.Unlock()
		if tail != "" {
			return fmt.Errorf("%v: %s", err, tail)
		}
		return err
	}
	return nil
}
