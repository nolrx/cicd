// Package scheduler provides the real auto-update triggers: a poller that
// watches enabled auto-update policies via `git ls-remote`, and the shared
// TriggerAutoUpdate used by the poller, the webhook endpoint, and the legacy
// simulate-commit handler. The "scheduler: auto-update watcher started" log
// line is no longer decorative.
package scheduler

import (
	"context"
	"fmt"
	"log"
	"os/exec"
	"strings"
	"time"

	"igame.github.com/cicd/server/internal/engine"
	"igame.github.com/cicd/server/internal/store"
)

// Scheduler polls enabled auto-update policies for new upstream commits.
type Scheduler struct {
	store    *store.Store
	engine   *engine.Engine
	interval time.Duration
	quit     chan struct{}
	done     chan struct{}
}

// New constructs a scheduler. interval <= 0 defaults to 60s.
func New(st *store.Store, eng *engine.Engine, interval time.Duration) *Scheduler {
	if interval <= 0 {
		interval = time.Minute
	}
	return &Scheduler{store: st, engine: eng, interval: interval,
		quit: make(chan struct{}), done: make(chan struct{})}
}

// Start launches the poll loop.
func (s *Scheduler) Start() {
	go func() {
		defer close(s.done)
		log.Printf("scheduler: auto-update watcher started (interval %s)", s.interval)
		t := time.NewTicker(s.interval)
		defer t.Stop()
		for {
			select {
			case <-s.quit:
				return
			case <-t.C:
				s.pollOnce(context.Background())
			}
		}
	}()
}

// Stop terminates the poll loop and waits for it.
func (s *Scheduler) Stop() {
	close(s.quit)
	<-s.done
}

// pollOnce checks every enabled policy for a new remote head.
func (s *Scheduler) pollOnce(ctx context.Context) {
	policies, err := s.store.EnabledPolicies(ctx)
	if err != nil {
		log.Printf("scheduler: list policies: %v", err)
		return
	}
	for i := range policies {
		p := policies[i]
		if p.ServerID == "" {
			continue
		}
		repo, err := s.store.GetRepo(ctx, p.RepoID)
		if err != nil {
			continue
		}
		sha, err := RemoteHead(ctx, repo.URL, p.Branch)
		if err != nil {
			_, _ = s.store.InsertAppLog(ctx, "warn", "scheduler", "",
				fmt.Sprintf("轮询 %s 失败: %v", repo.Name, err))
			continue
		}
		if sha == "" || sha == p.LastCommitSHA {
			continue
		}
		if _, err := TriggerAutoUpdate(ctx, s.store, s.engine, repo, &p, sha, "poll"); err != nil {
			log.Printf("scheduler: trigger %s: %v", repo.Name, err)
		}
	}
}

// RemoteHead resolves the tip commit of a branch via `git ls-remote` (10s cap).
func RemoteHead(ctx context.Context, url, branch string) (string, error) {
	if branch == "" {
		branch = "main"
	}
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "git", "ls-remote", url, "refs/heads/"+branch)
	cmd.Env = append(cmd.Environ(), "GIT_TERMINAL_PROMPT=0")
	out, err := cmd.Output()
	if err != nil {
		return "", fmt.Errorf("git ls-remote: %w", err)
	}
	fields := strings.Fields(string(out))
	if len(fields) == 0 {
		return "", nil // branch absent
	}
	sha := fields[0]
	if len(sha) > 7 {
		sha = sha[:7]
	}
	return sha, nil
}

// TriggerAutoUpdate creates an auto_update job for a detected commit, unless
// one is already pending/running for the repo (concurrency guard). Returns the
// created job, or nil when skipped.
func TriggerAutoUpdate(ctx context.Context, st *store.Store, eng *engine.Engine,
	repo *store.Repo, p *store.AutoUpdatePolicy, sha, trigger string) (*store.Job, error) {

	open, err := st.ListJobs(ctx, store.JobFilter{Type: "auto_update", RepoID: repo.ID,
		Statuses: []string{"created", "pending_approval", "queued", "running"}, Limit: 1})
	if err != nil {
		return nil, err
	}
	if len(open) > 0 {
		return nil, nil // an auto-update is already in flight; next round picks it up
	}

	server, err := st.GetServer(ctx, p.ServerID)
	if err != nil {
		return nil, fmt.Errorf("自动更新目标服务器不存在: %w", err)
	}
	_ = st.SetPolicyLastCommit(ctx, repo.ID, sha)

	target := "queued"
	if p.RequiresApproval {
		target = "pending_approval"
	}
	job := &store.Job{Type: "auto_update", RepoID: repo.ID, ServerID: server.ID,
		Environment: server.Environment, Trigger: trigger, Status: "created",
		RequiresApproval: p.RequiresApproval, ProdConfirmed: true, CreatedByRole: "system"}
	if err := st.CreateJob(ctx, job); err != nil {
		return nil, err
	}
	if err := eng.Prepare(ctx, job, target); err != nil {
		return nil, err
	}
	_, _ = st.InsertAppLog(ctx, "info", "scheduler", server.ID,
		fmt.Sprintf("检测到 %s 新提交 %s (%s)，已创建自动更新任务 %s", repo.Name, sha, trigger, job.ID))
	return job, nil
}
