package engine

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"time"

	"igame.github.com/cicd/server/internal/remote"
	"igame.github.com/cicd/server/internal/scanner"
	"igame.github.com/cicd/server/internal/store"
)

// Execution carries per-job state through its steps.
type Execution struct {
	e        *Engine
	Job      *store.Job
	Repo     *store.Repo
	Server   *store.Server
	Version  string
	Commit   string
	Detected *scanner.Detected
	logSeq   int64

	// ssh-driver release context (nil/empty for mock driver).
	Conn             remote.Conn
	DeployCfg        *store.DeployConfig
	Artifact         string // local tar.gz path produced by build/package
	PrevRel          string // remote release dir active before symlink switch (auto-rollback)
	RemoteHasRelease bool   // rollback fast-path: release dir still on target
	unlockBuild      func() // releases the per-repo build lock

	// scan context: the directory being inspected and whether it is a real
	// git clone (fixture scans keep the simulated branch/commit).
	ScanDir  string
	RealScan bool
}

// real reports whether this job executes against a real ssh-driver server.
func (ex *Execution) real() bool {
	return ex.Server != nil && ex.Server.Driver == "ssh"
}

// stepFn performs one step; returning an error fails the job.
type stepFn func(ctx context.Context, ex *Execution) error

type stepDef struct {
	name string
	run  stepFn
}

// run advances a claimed (already "running") job through its plan.
func (e *Engine) run(job *store.Job) {
	ctx, cancel := context.WithCancel(context.Background())
	e.cancelMu.Lock()
	e.cancels[job.ID] = cancel
	e.cancelMu.Unlock()
	defer func() {
		e.cancelMu.Lock()
		delete(e.cancels, job.ID)
		e.cancelMu.Unlock()
		cancel()
	}()

	ex := &Execution{e: e, Job: job}
	if seq, err := e.store.MaxJobLogSeq(ctx, job.ID); err == nil {
		ex.logSeq = seq
	}
	if job.RepoID != "" {
		ex.Repo, _ = e.store.GetRepo(ctx, job.RepoID)
	}
	if job.ServerID != "" {
		ex.Server, _ = e.store.GetServer(ctx, job.ServerID)
	}

	e.publishStatus(job.ID, "running")
	if job.Type == "scan" && ex.Repo != nil {
		_ = e.store.SetRepoScanStatus(ctx, ex.Repo.ID, "scanning")
	}
	e.prepare(ctx, ex)
	defer ex.closeConn()

	steps := planFor(job)
	for i := range steps {
		seq := i + 1
		sd := steps[i]
		_ = e.store.StartStep(ctx, job.ID, seq)
		e.publishStepSnapshot(ctx, job.ID, seq)
		if err := sd.run(ctx, ex); err != nil {
			// 取消优先于失败语义
			if errors.Is(err, context.Canceled) || ctx.Err() != nil {
				bg := context.Background()
				_ = e.store.FinishStep(bg, job.ID, seq, "failed", "已取消")
				e.publishStepSnapshot(bg, job.ID, seq)
				_ = e.store.SkipRemainingSteps(bg, job.ID)
				_ = e.store.UpdateJobStatus(bg, job.ID, "cancelled")
				ex.emit(bg, "warn", sd.name, "任务被取消")
				e.publishStatus(job.ID, "cancelled")
				e.publishDone(job.ID, "cancelled")
				_, _ = e.store.InsertAppLog(bg, "warn", "engine", job.ServerID,
					fmt.Sprintf("任务 %s (%s) 已被取消", job.ID, job.Type))
				return
			}
			_ = e.store.FinishStep(ctx, job.ID, seq, "failed", err.Error())
			e.publishStepSnapshot(ctx, job.ID, seq)
			ex.emit(ctx, "error", sd.name, err.Error())
			_ = e.store.SkipRemainingSteps(ctx, job.ID)
			_ = e.store.SetJobError(ctx, job.ID, err.Error())
			e.finalize(ctx, ex, "failed", err.Error())
			e.publishStatus(job.ID, "failed")
			e.publishDone(job.ID, "failed")
			_, _ = e.store.InsertAppLog(ctx, "error", "engine", job.ServerID,
				fmt.Sprintf("任务 %s (%s) 失败: %s", job.ID, job.Type, err.Error()))
			return
		}
		_ = e.store.FinishStep(ctx, job.ID, seq, "success", "")
		e.publishStepSnapshot(ctx, job.ID, seq)
	}

	_ = e.store.UpdateJobStatus(ctx, job.ID, "success")
	e.finalize(ctx, ex, "success", "")
	e.publishStatus(job.ID, "success")
	e.publishDone(job.ID, "success")
	_, _ = e.store.InsertAppLog(ctx, "info", "engine", job.ServerID,
		fmt.Sprintf("任务 %s (%s) 成功", job.ID, job.Type))
}

// prepare sets the version/commit for release & rollback before steps run. For
// ssh-driver releases the real commit is resolved later by pull_code.
func (e *Engine) prepare(ctx context.Context, ex *Execution) {
	switch ex.Job.Type {
	case "rollback":
		if ex.Job.RollbackHistoryID != "" {
			if h, err := e.store.GetHistory(ctx, ex.Job.RollbackHistoryID); err == nil {
				ex.Version = h.Version
				ex.Commit = h.CommitSHA
			}
		}
		if ex.Version == "" {
			ex.Version = ex.Job.TargetVersion
		}
	case "release", "auto_update":
		ex.Version = "rel-" + time.Now().Format("20060102-150405")
		if !ex.real() {
			ex.Commit = randSHA()
		}
	}
}

// closeConn releases the per-job connection reference (pooled underneath) and
// the per-repo build lock if held.
func (ex *Execution) closeConn() {
	if ex.Conn != nil {
		_ = ex.Conn.Close()
		ex.Conn = nil
	}
	if ex.unlockBuild != nil {
		ex.unlockBuild()
		ex.unlockBuild = nil
	}
}

// finalize performs type-specific terminal persistence (scan results / repo flags).
func (e *Engine) finalize(ctx context.Context, ex *Execution, status, reason string) {
	if ex.Job.Type != "scan" || ex.Repo == nil {
		return
	}
	res := &store.ScanResult{RepoID: ex.Repo.ID, JobID: ex.Job.ID, Status: status, StartedAt: ex.Job.CreatedAt}
	res.FinishedAt = store.NowMillis()
	if status == "success" && ex.Detected != nil {
		res.ProjectType = ex.Detected.ProjectType
		res.Branch = ex.Detected.Branch
		res.CommitSHA = ex.Detected.CommitSHA
		res.CommitMsg = ex.Detected.CommitMsg
		res.BuildCommand = ex.Detected.BuildCommand
		res.Detected = store.JSONMap(ex.Detected.Files)
		_ = e.store.ApplyScanToRepo(ctx, ex.Repo.ID, ex.Detected.ProjectType, ex.Detected.Branch, ex.Detected.BuildCommand)
	} else {
		res.ProjectType = "unknown"
		res.ErrorReason = reason
		_ = e.store.SetRepoScanStatus(ctx, ex.Repo.ID, "failed")
	}
	_ = e.store.InsertScanResult(ctx, res)
}

// emit appends a job log line and publishes it live.
func (ex *Execution) emit(ctx context.Context, level, step, msg string) {
	ex.logSeq++
	l, err := ex.e.store.AppendJobLog(ctx, ex.Job.ID, ex.logSeq, level, step, msg)
	if err == nil && l != nil {
		ex.e.hub.PublishFrame("job:"+ex.Job.ID, "log", ex.logSeq, l)
	}
}

// emitLine adapts emit to the streaming OnLine callback shape (build/deploy
// output). stderr lines are flagged warn so they stand out in the UI.
func (ex *Execution) emitLine(ctx context.Context, step string) func(stream, line string) {
	return func(stream, line string) {
		level := "info"
		if stream == "stderr" {
			level = "warn"
		}
		ex.emit(ctx, level, step, line)
	}
}

// work simulates a unit of step effort (a short delay). Mock driver only.
func (ex *Execution) work() {
	if ex.e.stepDelay > 0 {
		time.Sleep(ex.e.stepDelay)
	}
}

func (e *Engine) publishStepSnapshot(ctx context.Context, jobID string, seq int) {
	steps, err := e.store.ListSteps(ctx, jobID)
	if err != nil {
		return
	}
	for _, st := range steps {
		if st.Seq == seq {
			e.publishStep(jobID, st)
			return
		}
	}
}

func randSHA() string {
	var b [4]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "0000000"
	}
	return hex.EncodeToString(b[:])[:7]
}
