// Package engine runs jobs (release / rollback / auto_update / scan) as a
// simulated-but-stateful step machine. Steps emit live logs over the ws hub and
// persist every transition, so a browser can reconnect and backfill, and a
// restart never leaves a phantom "running" job.
package engine

import (
	"context"
	"log"
	"path/filepath"
	"sync"
	"time"

	"igame.github.com/cicd/server/internal/buildsvc"
	"igame.github.com/cicd/server/internal/remote"
	"igame.github.com/cicd/server/internal/store"
	"igame.github.com/cicd/server/internal/ws"
)

// Engine claims queued jobs and advances them.
type Engine struct {
	store       *store.Store
	hub         *ws.Hub
	fixturesDir string
	runtimeDir  string
	workers     int
	stepDelay   time.Duration

	remote *remote.Router
	builds *buildsvc.Service

	notify chan struct{}
	quit   chan struct{}
	wg     sync.WaitGroup

	cancelMu sync.Mutex
	cancels  map[string]context.CancelFunc // jobID -> cancel for running jobs
}

// New constructs an engine. stepDelay controls the simulated per-step duration
// (set to 0 in tests for speed).
func New(st *store.Store, hub *ws.Hub, fixturesDir, runtimeDir string, workers int, stepDelay time.Duration) *Engine {
	if workers < 1 {
		workers = 1
	}
	return &Engine{
		store:       st,
		hub:         hub,
		fixturesDir: fixturesDir,
		runtimeDir:  runtimeDir,
		workers:     workers,
		stepDelay:   stepDelay,
		remote:      remote.NewRouter(st),
		builds:      buildsvc.New(filepath.Join(filepath.Dir(runtimeDir), "workspace")),
		notify:      make(chan struct{}, 1),
		quit:        make(chan struct{}),
		cancels:     map[string]context.CancelFunc{},
	}
}

// Remote exposes the engine's dialer router so the API layer (connectivity
// test, terminal) shares the same SSH connection pool and TOFU state.
func (e *Engine) Remote() *remote.Router { return e.remote }

// Cancel aborts a running job's context. Returns false when the job is not
// currently running on this engine.
func (e *Engine) Cancel(jobID string) bool {
	e.cancelMu.Lock()
	defer e.cancelMu.Unlock()
	if c, ok := e.cancels[jobID]; ok {
		c()
		return true
	}
	return false
}

// Start runs restart recovery then spawns the worker pool.
func (e *Engine) Start(ctx context.Context) {
	e.recoverOnBoot(ctx)
	for i := 0; i < e.workers; i++ {
		e.wg.Add(1)
		go e.worker()
	}
	e.Wake()
}

// Stop signals workers to exit and waits for them.
func (e *Engine) Stop() {
	close(e.quit)
	e.wg.Wait()
}

// Wake nudges the workers to look for newly queued jobs.
func (e *Engine) Wake() {
	select {
	case e.notify <- struct{}{}:
	default:
	}
}

// StepNames returns the ordered step names for a job type, so a handler can
// pre-create the step rows when enqueuing a job.
func (e *Engine) StepNames(jobType string) []string {
	plan := planFor(&store.Job{Type: jobType})
	names := make([]string, len(plan))
	for i := range plan {
		names[i] = plan[i].name
	}
	return names
}

// Prepare creates the step rows for a job and then transitions it to target
// ("queued" or "pending_approval"), waking the workers when it becomes queued.
// The job must have been inserted with status "created" so a worker cannot claim
// it before its step rows exist.
func (e *Engine) Prepare(ctx context.Context, job *store.Job, target string) error {
	if err := e.store.InsertSteps(ctx, job.ID, e.StepNames(job.Type)); err != nil {
		return err
	}
	if err := e.store.UpdateJobStatus(ctx, job.ID, target); err != nil {
		return err
	}
	job.Status = target
	if target == "queued" {
		e.Wake()
	}
	return nil
}

func (e *Engine) worker() {
	defer e.wg.Done()
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		// Drain all currently-queued jobs.
		for {
			job, err := e.store.ClaimNextQueuedJob(context.Background())
			if err != nil {
				log.Printf("engine: claim error: %v", err)
				break
			}
			if job == nil {
				break
			}
			e.run(job)
		}
		select {
		case <-e.quit:
			return
		case <-e.notify:
		case <-ticker.C:
		}
	}
}

// recoverOnBoot applies fail-forward recovery: running non-scan jobs are failed,
// running scan jobs are re-queued, leftover queued jobs are picked up normally.
func (e *Engine) recoverOnBoot(ctx context.Context) {
	running, err := e.store.JobsByStatus(ctx, "running")
	if err != nil {
		log.Printf("engine: recovery query failed: %v", err)
		return
	}
	for i := range running {
		j := running[i]
		if j.Type == "scan" {
			_ = e.store.UpdateJobStatus(ctx, j.ID, "queued")
			continue
		}
		_ = e.store.SkipRemainingSteps(ctx, j.ID)
		_ = e.store.SetJobError(ctx, j.ID, "因服务重启而中断")
		e.publishStatus(j.ID, "failed")
		e.publishDone(j.ID, "failed")
		_, _ = e.store.InsertAppLog(ctx, "warn", "engine", j.ServerID, "job "+j.ID+" 因重启被标记为失败")
	}
}

// ---- hub publish helpers -------------------------------------------------

func (e *Engine) publishStatus(jobID, status string) {
	e.hub.PublishFrame("job:"+jobID, "status", 0, map[string]any{"jobId": jobID, "status": status})
}

func (e *Engine) publishStep(jobID string, step store.JobStep) {
	e.hub.PublishFrame("job:"+jobID, "step", 0, step)
}

func (e *Engine) publishDone(jobID, status string) {
	e.hub.PublishFrame("job:"+jobID, "done", 0, map[string]any{"jobId": jobID, "status": status})
}
