package engine

import (
	"context"
	"fmt"
	"path/filepath"

	"igame.github.com/cicd/server/internal/scanner"
	"igame.github.com/cicd/server/internal/store"
)

// planFor returns the ordered steps for a job type.
func planFor(job *store.Job) []stepDef {
	switch job.Type {
	case "scan":
		return scanPlan
	case "rollback":
		return rollbackPlan
	default: // release, auto_update
		return releasePlan
	}
}

var releasePlan = []stepDef{
	{"check_permission", stepCheckPermission},
	{"pull_code", stepPullCode},
	{"install_deps", stepInstallDeps},
	{"build", stepBuild},
	{"sync_dir", stepSyncDir},
	{"restart_service", stepRestartService},
	{"health_check", stepHealthCheck},
	{"record_history", stepRecordHistory},
}

var rollbackPlan = []stepDef{
	{"check_permission", stepCheckPermission},
	{"pull_code", stepCheckoutVersion},
	{"sync_dir", stepSyncDir},
	{"restart_service", stepRestartService},
	{"health_check", stepHealthCheck},
	{"record_history", stepRecordHistory},
}

var scanPlan = []stepDef{
	{"locate_fixture", stepLocateFixture},
	{"detect_manifests", stepDetectManifests},
	{"parse", stepParse},
	{"summarize", stepSummarize},
}

// ---- shared release/rollback steps --------------------------------------
//
// Each step dispatches by the target server's driver: "ssh" runs the real
// implementation (plans_real.go); "mock" keeps the original simulated
// behavior, so demo data and tests are unaffected.

func stepCheckPermission(ctx context.Context, ex *Execution) error {
	ex.emit(ctx, "info", "check_permission", "校验发布权限与目标环境...")
	if ex.real() {
		return realPreflight(ctx, ex)
	}
	ex.work()
	ex.emit(ctx, "info", "check_permission", fmt.Sprintf("环境=%s 角色已授权", ex.Job.Environment))
	return nil
}

func stepPullCode(ctx context.Context, ex *Execution) error {
	if ex.real() {
		return realPullCode(ctx, ex)
	}
	branch := "main"
	if ex.Repo != nil {
		branch = ex.Repo.DefaultBranch
	}
	ex.emit(ctx, "info", "pull_code", fmt.Sprintf("git fetch && checkout %s", branch))
	ex.work()
	ex.emit(ctx, "info", "pull_code", fmt.Sprintf("已拉取到 commit %s", ex.Commit))
	return nil
}

func stepCheckoutVersion(ctx context.Context, ex *Execution) error {
	if ex.real() {
		return realCheckoutVersion(ctx, ex)
	}
	ex.emit(ctx, "info", "pull_code", fmt.Sprintf("回滚检出版本 %s (commit %s)", ex.Version, ex.Commit))
	ex.work()
	return nil
}

func stepInstallDeps(ctx context.Context, ex *Execution) error {
	if ex.real() {
		return realInstallDeps(ctx, ex)
	}
	cmd := "npm install"
	if ex.Repo != nil {
		switch ex.Repo.ProjectType {
		case "go":
			cmd = "go mod download"
		case "docker":
			cmd = "docker pull base image"
		case "generic":
			cmd = "（无依赖安装步骤）"
		}
	}
	ex.emit(ctx, "info", "install_deps", "安装依赖: "+cmd)
	ex.work()
	ex.emit(ctx, "info", "install_deps", "依赖安装完成")
	return nil
}

func stepBuild(ctx context.Context, ex *Execution) error {
	if ex.real() {
		return realBuild(ctx, ex)
	}
	cmd := "npm run build"
	if ex.Repo != nil && ex.Repo.BuildCommand != "" {
		cmd = ex.Repo.BuildCommand
	}
	ex.emit(ctx, "info", "build", "执行构建: "+cmd)
	ex.work()
	ex.emit(ctx, "info", "build", "构建产物已生成")
	return nil
}

func stepSyncDir(ctx context.Context, ex *Execution) error {
	ex.emit(ctx, "info", "sync_dir", "同步构建产物到目标目录...")
	if ex.real() {
		return realSyncDir(ctx, ex)
	}
	ex.work()
	if ex.Server != nil && ex.Version != "" {
		rel := filepath.Join(ex.e.runtimeDir, "servers", ex.Server.ID, "releases", ex.Version)
		if status, msg := scanner.CreateDir(rel); status == scanner.DirError {
			return fmt.Errorf("同步目录失败: %s", msg)
		}
		ex.emit(ctx, "info", "sync_dir", "已写入发布目录 releases/"+ex.Version)
	}
	return nil
}

func stepRestartService(ctx context.Context, ex *Execution) error {
	if ex.real() {
		return realRestartService(ctx, ex)
	}
	ex.emit(ctx, "info", "restart_service", "通过 SSH 重启服务 (pm2 reload)...")
	ex.work()
	if ex.Server != nil && ex.Server.MockOutcome != "success" {
		return fmt.Errorf("无法连接到目标服务器 %s: %s", ex.Server.Name, mockReason(ex.Server.MockOutcome))
	}
	ex.emit(ctx, "info", "restart_service", "服务已重启")
	return nil
}

func stepHealthCheck(ctx context.Context, ex *Execution) error {
	if ex.real() {
		return realHealthCheck(ctx, ex)
	}
	ex.emit(ctx, "info", "health_check", "健康检查 GET /healthz ...")
	ex.work()
	ex.emit(ctx, "info", "health_check", "健康检查通过 (200 OK)")
	return nil
}

func stepRecordHistory(ctx context.Context, ex *Execution) error {
	if ex.Repo == nil {
		return fmt.Errorf("缺少仓库信息，无法记录发布历史")
	}
	note := "release " + ex.Version
	if ex.Job.Type == "rollback" {
		note = "rollback to " + ex.Version
	}
	_, err := ex.e.store.RecordHistory(ctx, &store.ReleaseHistory{
		RepoID:    ex.Repo.ID,
		ServerID:  ex.Job.ServerID,
		JobID:     ex.Job.ID,
		Version:   ex.Version,
		CommitSHA: ex.Commit,
		Note:      note,
	})
	if err != nil {
		return err
	}
	ex.emit(ctx, "info", "record_history", "已记录发布历史，当前版本 "+ex.Version)
	return nil
}

// ---- scan steps ----------------------------------------------------------

// stepLocateFixture resolves the directory to inspect. A present fixture keeps
// the original simulated behavior (demo repos); otherwise the repository is
// really cloned/fetched into the build workspace.
func stepLocateFixture(ctx context.Context, ex *Execution) error {
	if ex.Repo == nil {
		return fmt.Errorf("缺少仓库信息")
	}
	ex.emit(ctx, "info", "locate_fixture", "定位代码: "+ex.Repo.URL)
	if ex.Repo.FixturePath != "" {
		fixture := filepath.Join(ex.e.fixturesDir, ex.Repo.FixturePath)
		if status, _ := scanner.CheckDir(fixture); status == scanner.DirPresent {
			ex.work()
			ex.ScanDir = fixture
			ex.emit(ctx, "info", "locate_fixture", "代码目录就绪（本地 fixture）")
			return nil
		}
	}
	// real clone/fetch into the shared build workspace
	ex.unlockBuild = ex.e.builds.Lock(ex.Repo.ID)
	if _, err := ex.e.builds.Sync(ctx, ex.Repo, ex.Repo.DefaultBranch, ex.emitLine(ctx, "locate_fixture")); err != nil {
		return fmt.Errorf("找不到代码目录 %s（仓库无法访问: %v）", ex.Repo.FixturePath, err)
	}
	ex.ScanDir = ex.e.builds.SrcDir(ex.Repo.ID)
	ex.RealScan = true
	ex.emit(ctx, "info", "locate_fixture", "代码目录就绪（git 克隆）")
	return nil
}

func stepDetectManifests(ctx context.Context, ex *Execution) error {
	ex.emit(ctx, "info", "detect_manifests", "扫描清单文件 (package.json / go.mod / Dockerfile / *.yaml)...")
	ex.work()
	d, err := scanner.Detect(ex.ScanDir)
	if err != nil {
		return fmt.Errorf("扫描失败: %v", err)
	}
	if ex.RealScan {
		// replace the simulated branch/commit with real git values
		if branch, sha, msg, err := ex.e.builds.GitInfo(ctx, ex.Repo.ID); err == nil {
			d.Branch, d.CommitSHA, d.CommitMsg = branch, sha, msg
		}
	}
	ex.Detected = d
	return nil
}

func stepParse(ctx context.Context, ex *Execution) error {
	if ex.Detected == nil {
		return fmt.Errorf("未检测到任何清单")
	}
	ex.work()
	for k, v := range ex.Detected.Files {
		ex.emit(ctx, "info", "parse", fmt.Sprintf("发现 %v -> %v", k, v))
	}
	return nil
}

func stepSummarize(ctx context.Context, ex *Execution) error {
	d := ex.Detected
	ex.work()
	ex.emit(ctx, "info", "summarize", fmt.Sprintf("类型=%s 分支=%s commit=%s 构建命令=%q",
		d.ProjectType, d.Branch, d.CommitSHA, d.BuildCommand))
	return nil
}

func mockReason(outcome string) string {
	switch outcome {
	case "timeout":
		return "SSH timeout"
	case "refused":
		return "connection refused"
	case "auth_failed":
		return "authentication failed"
	default:
		return outcome
	}
}
