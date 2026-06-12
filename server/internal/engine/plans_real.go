package engine

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"path"
	"strings"
	"time"

	"igame.github.com/cicd/server/internal/remote"
)

// Real (driver=ssh) step implementations. Layout on the target host follows
// the Capistrano convention:
//
//	{deploy_path}/releases/{version}/   one directory per release
//	{deploy_path}/current               atomic symlink to the active release
//	{deploy_path}/shared/config/        pushed config files (module eight)

// healthBackoff is the initial probe retry delay (shrunk in tests).
var healthBackoff = 500 * time.Millisecond

// realPreflight loads the deploy config and dials the target server. Both are
// kept on the Execution for the following steps.
func realPreflight(ctx context.Context, ex *Execution) error {
	if ex.Repo == nil || ex.Server == nil {
		return fmt.Errorf("缺少仓库或服务器信息")
	}
	cfg, err := ex.e.store.GetDeployConfig(ctx, ex.Repo.ID, ex.Server.ID)
	if err != nil {
		return fmt.Errorf("该项目在服务器 %s 上未配置部署参数（部署路径/重启命令），请先在项目页完成部署配置", ex.Server.Name)
	}
	conn, err := remote.DialServer(ctx, ex.e.remote, ex.e.store, ex.Server)
	if err != nil {
		_, msg := remote.StatusFor(err)
		return fmt.Errorf("无法连接目标服务器 %s: %s", ex.Server.Name, msg)
	}
	ex.Conn = conn
	ex.DeployCfg = cfg
	ex.emit(ctx, "info", "check_permission", fmt.Sprintf("目标机连接成功，部署路径 %s", cfg.DeployPath))
	return nil
}

// sh runs a remote command, streaming output into the job log; a non-zero exit
// code fails the step with the stderr tail.
func (ex *Execution) sh(ctx context.Context, step, cmd string) error {
	res, err := ex.Conn.Run(ctx, cmd, remote.RunOpts{OnLine: ex.emitLine(ctx, step)})
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return fmt.Errorf("远程命令退出码 %d: %s", res.ExitCode, tailLines(res.Stderr, 3))
	}
	return nil
}

// shq single-quotes s for safe interpolation into a remote shell command.
func shq(s string) string {
	return "'" + strings.ReplaceAll(s, "'", `'\''`) + "'"
}

func tailLines(s string, n int) string {
	lines := strings.Split(strings.TrimSpace(s), "\n")
	if len(lines) > n {
		lines = lines[len(lines)-n:]
	}
	return strings.Join(lines, " | ")
}

// realPullCode syncs the workspace clone and resolves the real HEAD commit.
func realPullCode(ctx context.Context, ex *Execution) error {
	branch := ex.Repo.DefaultBranch
	if branch == "" {
		branch = "main"
	}
	ex.emit(ctx, "info", "pull_code", fmt.Sprintf("同步代码仓库 %s (分支 %s)...", ex.Repo.URL, branch))
	ex.unlockBuild = ex.e.builds.Lock(ex.Repo.ID)
	commit, err := ex.e.builds.Sync(ctx, ex.Repo, branch, ex.emitLine(ctx, "pull_code"))
	if err != nil {
		return err
	}
	if len(commit) > 7 {
		commit = commit[:7]
	}
	ex.Commit = commit
	ex.emit(ctx, "info", "pull_code", "已拉取到 commit "+commit)
	return nil
}

// realCheckoutVersion prepares a rollback: reuse the remote release dir when it
// still exists, otherwise fall back to the locally archived artifact.
func realCheckoutVersion(ctx context.Context, ex *Execution) error {
	ex.emit(ctx, "info", "pull_code", fmt.Sprintf("回滚目标版本 %s (commit %s)", ex.Version, ex.Commit))
	relDir := path.Join(ex.DeployCfg.DeployPath, "releases", ex.Version)
	res, err := ex.Conn.Run(ctx, "test -d "+shq(relDir), remote.RunOpts{})
	if err != nil {
		return err
	}
	if res.ExitCode == 0 {
		ex.RemoteHasRelease = true
		ex.emit(ctx, "info", "pull_code", "目标机上版本目录仍存在，直接切换")
		return nil
	}
	artifact := ex.e.builds.ArtifactPath(ex.Repo.ID, ex.Version)
	if _, err := os.Stat(artifact); err != nil {
		return fmt.Errorf("版本 %s 在目标机已被清理，且本地产物归档不存在，无法回滚", ex.Version)
	}
	ex.Artifact = artifact
	ex.emit(ctx, "info", "pull_code", "目标机版本已清理，将从本地产物归档重新上传")
	return nil
}

// realInstallDeps installs dependencies in the workspace by project type.
func realInstallDeps(ctx context.Context, ex *Execution) error {
	var cmd string
	switch ex.Repo.ProjectType {
	case "node":
		cmd = "npm install"
	case "go":
		cmd = "go mod download"
	}
	if cmd == "" {
		ex.emit(ctx, "info", "install_deps", "该项目类型无依赖安装步骤，跳过")
		return nil
	}
	ex.emit(ctx, "info", "install_deps", "安装依赖: "+cmd)
	if err := ex.e.builds.Run(ctx, ex.Repo.ID, cmd, ex.emitLine(ctx, "install_deps")); err != nil {
		return fmt.Errorf("依赖安装失败: %w", err)
	}
	ex.emit(ctx, "info", "install_deps", "依赖安装完成")
	return nil
}

// realBuild runs the repo build command and packages the artifact tar.gz.
func realBuild(ctx context.Context, ex *Execution) error {
	if cmd := ex.Repo.BuildCommand; cmd != "" {
		ex.emit(ctx, "info", "build", "执行构建: "+cmd)
		if err := ex.e.builds.Run(ctx, ex.Repo.ID, cmd, ex.emitLine(ctx, "build")); err != nil {
			return fmt.Errorf("构建失败: %w", err)
		}
	} else {
		ex.emit(ctx, "info", "build", "未配置构建命令，直接打包源码")
	}
	artifact, err := ex.e.builds.Package(ex.Repo.ID, ex.Version)
	if err != nil {
		return fmt.Errorf("产物打包失败: %w", err)
	}
	ex.Artifact = artifact
	if fi, err := os.Stat(artifact); err == nil {
		ex.emit(ctx, "info", "build", fmt.Sprintf("构建产物已生成 (%.1f MB)", float64(fi.Size())/1024/1024))
	}
	return nil
}

// realSyncDir uploads + unpacks the artifact (unless the release dir already
// exists, rollback fast-path), atomically switches the current symlink, and
// prunes old releases beyond keep_releases.
func realSyncDir(ctx context.Context, ex *Execution) error {
	cfg := ex.DeployCfg
	base := cfg.DeployPath
	relDir := path.Join(base, "releases", ex.Version)

	// remember the active release for auto-rollback on failed health check
	if res, err := ex.Conn.Run(ctx, "readlink "+shq(path.Join(base, "current")), remote.RunOpts{}); err == nil && res.ExitCode == 0 {
		ex.PrevRel = strings.TrimSpace(res.Stdout)
	}

	if !ex.RemoteHasRelease {
		if ex.Artifact == "" {
			return fmt.Errorf("缺少构建产物，无法同步")
		}
		tmpTar := path.Join(base, "tmp-"+ex.Version+".tar.gz")
		ex.emit(ctx, "info", "sync_dir", "上传产物到目标机...")
		if err := ex.sh(ctx, "sync_dir", "mkdir -p "+shq(path.Join(base, "releases"))+" "+shq(path.Join(base, "shared"))); err != nil {
			return err
		}
		if err := ex.Conn.Upload(ctx, ex.Artifact, tmpTar); err != nil {
			return fmt.Errorf("产物上传失败: %w", err)
		}
		unpack := fmt.Sprintf("mkdir -p %s && tar -xzf %s -C %s && rm -f %s",
			shq(relDir), shq(tmpTar), shq(relDir), shq(tmpTar))
		if err := ex.sh(ctx, "sync_dir", unpack); err != nil {
			return fmt.Errorf("产物解压失败: %w", err)
		}
	}

	// atomic switch: relative symlink keeps the layout relocatable
	swit := fmt.Sprintf("cd %s && ln -sfn %s current", shq(base), shq("releases/"+ex.Version))
	if err := ex.sh(ctx, "sync_dir", swit); err != nil {
		return fmt.Errorf("切换 current 失败: %w", err)
	}
	ex.emit(ctx, "info", "sync_dir", "current -> releases/"+ex.Version)

	// prune old releases (best effort; lexical sort works for rel-<timestamp>)
	keep := cfg.KeepReleases
	if keep > 0 {
		prune := fmt.Sprintf("cd %s && ls -1 | sort | head -n -%d | xargs -r rm -rf -- || true",
			shq(path.Join(base, "releases")), keep)
		_, _ = ex.Conn.Run(ctx, prune, remote.RunOpts{})
	}
	return nil
}

// realRestartService runs the configured restart command on the target.
func realRestartService(ctx context.Context, ex *Execution) error {
	cmd := ex.DeployCfg.RestartCommand
	if strings.TrimSpace(cmd) == "" {
		ex.emit(ctx, "info", "restart_service", "未配置重启命令，跳过")
		return nil
	}
	ex.emit(ctx, "info", "restart_service", "执行重启命令: "+cmd)
	if err := ex.sh(ctx, "restart_service", cmd); err != nil {
		return fmt.Errorf("服务重启失败: %w", err)
	}
	ex.emit(ctx, "info", "restart_service", "服务已重启")
	return nil
}

// realHealthCheck probes the health URL with exponential backoff; on failure it
// switches the symlink back to the previous release and restarts (auto
// rollback) before failing the job.
func realHealthCheck(ctx context.Context, ex *Execution) error {
	url := ex.DeployCfg.HealthCheckURL
	if strings.TrimSpace(url) == "" {
		ex.emit(ctx, "warn", "health_check", "未配置健康检查 URL，跳过探活")
		return nil
	}
	client := &http.Client{Timeout: 5 * time.Second}
	delay := healthBackoff
	var lastErr error
	for i := 1; i <= 5; i++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
		if err != nil {
			return err
		}
		resp, err := client.Do(req)
		if err == nil {
			code := resp.StatusCode
			_ = resp.Body.Close()
			if code >= 200 && code < 300 {
				ex.emit(ctx, "info", "health_check", fmt.Sprintf("健康检查通过 (%d, 第 %d 次)", code, i))
				return nil
			}
			lastErr = fmt.Errorf("HTTP %d", code)
		} else {
			lastErr = err
		}
		ex.emit(ctx, "warn", "health_check", fmt.Sprintf("第 %d 次探活失败: %v", i, lastErr))
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(delay):
		}
		delay *= 2
	}

	if ex.PrevRel != "" && ex.PrevRel != "releases/"+ex.Version {
		ex.emit(ctx, "warn", "health_check", "健康检查连续失败，自动回退到 "+ex.PrevRel)
		base := ex.DeployCfg.DeployPath
		back := fmt.Sprintf("cd %s && ln -sfn %s current", shq(base), shq(ex.PrevRel))
		if err := ex.sh(ctx, "health_check", back); err == nil {
			if cmd := ex.DeployCfg.RestartCommand; strings.TrimSpace(cmd) != "" {
				_ = ex.sh(ctx, "health_check", cmd)
			}
			ex.emit(ctx, "warn", "health_check", "已自动回退并重启上一版本")
		} else {
			ex.emit(ctx, "error", "health_check", "自动回退失败: "+err.Error())
		}
		return fmt.Errorf("健康检查失败 (%v)，已自动回退到上一版本", lastErr)
	}
	return fmt.Errorf("健康检查失败: %v", lastErr)
}
