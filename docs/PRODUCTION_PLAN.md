# 上线实现方案：真实执行层 + 认证体系

目标：把当前"仿真但有状态"的 CI/CD 控制台升级为可对真实服务器执行发布的系统，
打通 **登录 → 服务器接入 → 仓库扫描 → 构建 → 部署 → 健康检查 → 回滚 → 自动更新 → 终端 → 审计** 全链路。

核心原则：

1. **双驱动并存**：`Server.driver = mock | ssh`。mock 保留现有全部演示/测试行为，
   ssh 走真实执行。所有现有 go test 与 demo 种子数据不受影响，可逐台服务器切换。
2. **执行抽象**：所有远程操作收敛到一个 `remote.Conn` 接口，引擎/终端/连通测试共用。
3. **构建与部署分离**：构建发生在控制台本机 workspace（后期可 Docker 化），
   产物通过 SFTP 推送到目标机，远端只做"解压 → 切 symlink → 重启 → 探活"。
4. **认证先行**：不解决"X-Role 头自报身份"，其余一切安全措施无意义。
   RBAC 矩阵（rbac 包）与审计（audit 包）原样保留，只是把"角色"绑定到"经过认证的用户"。

---

## 模块一：认证体系（替换 X-Role 仿真）

### 1.1 数据模型 — `migrations/0003_users_auth.sql`

```sql
CREATE TABLE users (
  id            TEXT PRIMARY KEY,            -- store.NewID("usr")
  username      TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,               -- bcrypt cost 12
  role          TEXT NOT NULL DEFAULT 'viewer',
  is_active     INTEGER NOT NULL DEFAULT 1,
  last_login_at INTEGER,
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL
);

-- sessions 表扩展：绑定用户、token 哈希、过期时间
ALTER TABLE sessions ADD COLUMN user_id    TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN token_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN expires_at INTEGER NOT NULL DEFAULT 0;
CREATE INDEX idx_sessions_token ON sessions(token_hash);
```

要点：

- 会话 token：256-bit 随机值，**只下发给 cookie，DB 存 SHA-256 哈希**（拖库不可重放）。
- cookie：`HttpOnly + SameSite=Lax`，TLS 下加 `Secure`。绝对有效期 7 天 + 空闲 24h 滑动过期。
- 首次启动无任何用户时：从 `CICD_ADMIN_PASSWORD` 创建 admin；未设置则生成随机密码
  **只在 stdout 打印一次**（参考 Grafana/Jenkins 的做法）。

### 1.2 新包 `server/internal/auth`

```go
func HashPassword(pw string) (string, error)          // bcrypt
func VerifyPassword(hash, pw string) bool
func NewSessionToken() (token, tokenHash string)      // crypto/rand + sha256
type LoginLimiter // 内存令牌桶：5 次/分钟 per (IP, username)，防爆破
```

### 1.3 API 改造（`handlers_auth.go` 重写）

| 端点 | 行为 |
|---|---|
| `POST /api/auth/login` | {username, password} → 校验 + 限流 → 建会话 → Set-Cookie；审计成功与失败 |
| `POST /api/auth/logout` | 删除会话 + 清 cookie；审计 |
| `GET  /api/auth/me` | 当前用户 + 角色 + permissions（替代现 GET /auth/role） |
| `GET/POST/PATCH/DELETE /api/users*` | 用户管理，仅 admin（rbac 新增 `user.manage` 动作）；改角色/禁用/重置密码均审计 |

**删除** `POST /api/auth/role` 角色自助切换（这是仿真的核心漏洞）。

### 1.4 中间件改造（`middleware.go`）

```
解析顺序（新）：cookie → 查 sessions（校验 token_hash + expires_at）→ 取 user → 取 role
未登录：API 返回 401（前端跳登录页）。
X-Role 头：仅当 CICD_DEV_AUTH=true（默认 false）时才被信任，方便本地开发与现有测试。
```

CSRF 防护（双保险）：

- 所有非 GET 请求要求自定义头 `X-CSRF-Token`，值与登录时下发的非 HttpOnly cookie 一致（double-submit）。
- WebSocket 升级校验 `Origin` 必须与服务自身 origin 一致。

### 1.5 前端改造（`web/src`）

- 新增登录页 + `AuthContext`；`http.ts`：删除 localStorage 角色与 `X-Role` 头，
  改为携带 CSRF 头；401 统一拦截跳登录。
- 顶栏"角色切换器"改为只读的"当前用户/角色"显示；用户管理页（admin）。
- `rbac.ts` 不变（继续做 UX 级按钮隐藏，服务端仍是唯一权威）。

---

## 模块二：SSH 执行层 — 新包 `server/internal/remote`

### 2.1 接口（引擎 / 终端 / 连通测试共用）

```go
type RunOpts struct {
    Timeout time.Duration
    OnLine  func(stream, line string) // 流式回调 → 引擎 emit 真实日志
}
type Result struct { ExitCode int; Stdout, Stderr string; Latency time.Duration }

type Conn interface {
    Run(ctx context.Context, cmd string, opts RunOpts) (Result, error)
    Upload(ctx context.Context, localPath, remotePath string) error // SFTP，目录递归
    Shell(ctx context.Context, pty PtyConfig) (io.ReadWriteCloser, error) // 终端用
    Close() error
}

type Dialer interface {
    Dial(ctx context.Context, srv *store.Server, key *store.SSHKey) (Conn, error)
}
```

两个实现：

- `sshDialer`：`golang.org/x/crypto/ssh` + `github.com/pkg/sftp`。
- `mockDialer`：完整复刻现有 MockOutcome/MockLatencyMs 行为（含 timeout/refused/auth_failed），
  现有引擎测试改用它注入。

### 2.2 服务器模型扩展 — `migrations/0004_server_ssh.sql`

```sql
ALTER TABLE servers ADD COLUMN driver    TEXT NOT NULL DEFAULT 'mock'; -- mock | ssh
ALTER TABLE servers ADD COLUMN username  TEXT NOT NULL DEFAULT 'deploy';
ALTER TABLE servers ADD COLUMN host_key  TEXT NOT NULL DEFAULT '';     -- known_hosts 行
```

- **Host key 校验（TOFU）**：首次连接记录主机指纹存入 `host_key`，之后严格校验；
  不匹配即报错 + 审计（防中间人）。UI 提供"重置主机指纹"按钮（admin，审计）。
- **连接池**：按 serverID 缓存 `ssh.Client`，空闲 5 分钟关闭，断线自动重拨；
  每服务器并发 session 上限（防止把目标机打挂）。

### 2.3 真实连通性测试（`handlers_servers.go: testServer`）

driver=ssh：实际 Dial + `echo ok`，回写真实延迟与错误（auth/timeout/refused 原样映射到现有 status 枚举）。
driver=mock：保持现状。前端无需改动 —— 响应结构不变。

### 2.4 SSH 密钥真实化（`handlers_sshkeys.go`）

- 生成：服务端生成 ed25519 密钥对（`crypto/ed25519` + `ssh.NewPublicKey`）。
- 指纹：`ssh.FingerprintSHA256` 真算，替换 mock 拼接。
- 私钥**加密落库**（见模块五），reveal 端点保持审计不变。

---

## 模块三：Job 引擎真实步骤

### 3.1 部署配置 — 新表 `deploy_configs`（migration 0005）

发布需要的"目标机上下文"目前不存在，新增：

```sql
CREATE TABLE deploy_configs (
  id               TEXT PRIMARY KEY,
  repo_id          TEXT NOT NULL,
  server_id        TEXT NOT NULL,
  deploy_path      TEXT NOT NULL,              -- 如 /srv/apps/shop-web
  restart_command  TEXT NOT NULL,              -- 如 sudo systemctl restart shop-web
  health_check_url TEXT NOT NULL,              -- 如 http://10.0.0.5:3000/healthz
  keep_releases    INTEGER NOT NULL DEFAULT 5,
  UNIQUE(repo_id, server_id), ...
);
```

远端目录布局（业界标准 Capistrano 式）：

```
{deploy_path}/
  releases/rel-20260611-093000-a1b2c3d/   # 每次发布一个目录
  current -> releases/rel-.../            # 原子 symlink 切换
  shared/config/                          # 配置文件下发目录（模块八）
```

### 3.2 本机构建工作区 — 新包 `server/internal/buildsvc`

- 路径：`data/workspace/{repoId}/src`（git 仓库）与 `.../dist`（产物暂存）。
- git 操作通过系统 git 二进制 shell out（凭证兼容性最好）：
  - SSH 协议仓库：`GIT_SSH_COMMAND="ssh -i <临时密钥文件> -o StrictHostKeyChecking=..."`，
    临时私钥文件 0600、用完即删。
  - HTTPS+token 仓库：credential helper 注入，**绝不拼进 URL**（防进程列表/日志泄漏）。
- 构建：`os/exec` 执行 `repo.BuildCommand`，context 超时（默认 15 分钟，可配），
  stdout/stderr 逐行回调 → `ex.emit` → 用户在浏览器看到**真实构建日志流**。
- **每仓库互斥锁**：同一 repo 同时只允许一个构建（内存 mutex map），避免 workspace 冲突。
- 日志卫生：emit 前用已知 secret 值做替换过滤（复用 secret.Mask）。

### 3.3 步骤改造对照（plans.go）

| 步骤 | 现状 | 真实实现（driver=ssh） |
|---|---|---|
| check_permission | sleep + emit | 加载 deploy_config；`Dial` 预检目标机可达 |
| pull_code | emit 假日志 | workspace clone/fetch + checkout；`git rev-parse HEAD` 取**真实 commit**（替换 runner.go 的 randSHA）|
| install_deps / build | emit 假日志 | buildsvc 真实执行，流式日志 |
| sync_dir | 本地建目录 | 产物打 tar.gz → SFTP 上传 → 远端解压到 `releases/{version}` → `ln -sfn` 原子切换 current → 按 keep_releases 清理旧版本 |
| restart_service | 查 MockOutcome | `Conn.Run(restart_command)`，非零退出码即失败，stderr 入日志 |
| health_check | emit 假 200 | HTTP GET health_check_url，重试 5 次指数退避；**失败自动把 symlink 切回上一版并重启**（自动回滚），再标记任务失败 |
| record_history | 真实 | 不变（commit 已是真值） |

回滚（rollback plan）：不重新构建 —— 远端 `releases/` 还在就直接切 symlink + 重启 + 探活；
已被清理则从历史产物重新上传（产物归档保留在 `data/workspace/{repoId}/artifacts/{version}.tar.gz`）。

### 3.4 引擎机制调整

- `Execution` 增加 `Conn remote.Conn`、`DeployCfg`、`Workspace` 字段；`ex.work()`/`stepDelay`
  仅在 mock driver 下生效。
- **运行中取消**：现在 cancelJob 只允许取消未运行任务。真实执行耗时长，需要支持中断：
  引擎维护 `map[jobID]context.CancelFunc`，cancel 时终止 exec/ssh，任务标记 cancelled。
- 重启恢复语义不变（running 非 scan → failed），但远端可能残留半成品 release 目录：
  recoverOnBoot 追加一条"残留清理"应用日志提示。

---

## 模块四：终端真实化

- driver=ssh：新 WS 端点 `/ws/terminal/{serverId}` → `Conn.Shell()` 申请 PTY
  （xterm-256color，窗口 resize 透传），前端换用 **xterm.js** 全双工渲染。
- driver=mock：保留现有沙箱模拟终端（演示模式不动）。
- 安全模型调整：PTY 是字符流，现有 policy 正则在 ssh 模式下拦不住（可被 base64、续行绕过）。
  真实方案分层：
  1. 控制台层：viewer 禁入终端；prod 服务器开终端需二次确认；开/关会话均审计。
  2. 目标机层（文档约定）：deploy 用户 + sudoers 白名单限制可重启的服务。
  3. 审计层：会话全量录制（输入+输出按帧存 `terminal_recordings` 表），可回放。
- policy 包继续用于 mock 终端与"快捷命令"按钮（非交互式 `Conn.Run` 路径仍走 policy 检查）。

---

## 模块五：密文加密（secret 包扩展）

- 主密钥：`CICD_MASTER_KEY`（base64 编码 32 字节）。prod 模式必填，缺失则拒绝启动；
  dev 模式可自动生成写入 `data/master.key`（0600）。
- 新文件 `secret/crypto.go`：AES-256-GCM，密文格式 `v1:<base64(nonce|cipher)>`（带版本号便于轮换）。
- 加密对象：
  - `ssh_keys.private_key`
  - `config_versions.content`（**整体加密**，masking 逻辑在解密后运行，现有 Detect/Mask/Restore 不用改）
  - 模块七的 git 凭证 token
- 存量迁移：启动时扫描无 `v1:` 前缀的行就地加密（幂等）。
- 种子数据中的演示明文密码仅在 mock 环境保留。

---

## 模块六：自动更新 — 真实触发源

### 6.1 轮询调度器 — 新包 `server/internal/scheduler`

```
每 60s（CICD_POLL_INTERVAL）遍历 enabled 的 auto_update_policies：
  git ls-remote <repo.URL> refs/heads/<branch>   （带凭证，10s 超时）
  → SHA != policy.LastCommitSHA
  → 创建 auto_update job（trigger="poll"），复用现 simulateCommit 流程
     （把 handlers_jobs.go 里的创建逻辑抽成 service 函数供 handler 与 scheduler 共用）
并发保护：该 repo 已有未结束的 auto_update job 则本轮跳过。
```

### 6.2 Webhook（即时触发）

- `POST /api/webhooks/git/{repoId}`：免登录但**强制 HMAC 验签**
  （repo 增加 `webhook_secret` 列，兼容 GitHub `X-Hub-Signature-256` / GitLab `X-Gitlab-Token`）+ 限流。
- push event 分支匹配 policy.Branch → 创建 job（trigger="webhook"）。
- `simulate-commit` 接口保留，仅 driver=mock 的目标可用（演示能力不丢）。

---

## 模块七：仓库扫描真实化（scanner）

- repos 增加凭证引用：`credential_id`（新表 `git_credentials`：ssh key 引用或加密 token）。
- scan plan 的 `locate_fixture` → `fetch_source`：clone/fetch 到 workspace
  （与构建共用，省一次 clone）；`detect_manifests/parse` 逻辑照旧，跑在真实代码上；
  commit SHA / message / 分支用 `git log -1` / `rev-parse --abbrev-ref HEAD` 真值，
  删除 scanner 里的随机生成。
- `fixture_path` 字段保留给 mock 仓库。

---

## 模块八：配置文件真实下发

打通"配置管理 → 真实生效"：

- 配置保存新版本后，新增"下发"动作：`POST /api/configs/{id}/push` →
  解密 → SFTP 写到 `{deploy_path}/shared/config/{rel_path}`（写临时文件 + rename 原子替换）→
  可选触发 restart_command → 回写下发状态；成功/失败均审计。
- release 的 sync_dir 步骤完成后自动 symlink `shared/config` 进新 release 目录（配置随版本生效）。

---

## 模块九：平台自身安全与运维

| 项 | 方案 |
|---|---|
| TLS | config 增 `CICD_TLS_CERT/CICD_TLS_KEY` → ListenAndServeTLS；推荐生产前置 Caddy/Nginx 反代（文档说明），开 HSTS；TLS 下 cookie 加 Secure |
| 请求防护 | `http.MaxBytesReader`（1MB）；全局 Read/Write timeout |
| 备份 | 内置每日 `VACUUM INTO data/backup/cicd-YYYYMMDD.db`，保留 7 份（SQLite + WAL 单机内网够用，无需换库） |
| 优雅停机 | engine.Stop 等待当前 step 收尾（构建/上传步骤响应 ctx 取消）|
| 新配置项汇总 | `CICD_ADMIN_PASSWORD` `CICD_DEV_AUTH` `CICD_MASTER_KEY` `CICD_TLS_CERT/KEY` `CICD_POLL_INTERVAL` `CICD_BUILD_TIMEOUT` |

新增依赖：`golang.org/x/crypto`（ssh/bcrypt）、`github.com/pkg/sftp`；构建机要求系统 git；前端加 `xterm.js`。

---

## 端到端链路验收（全部打通后的真实流程）

```
登录(admin) → 用户管理建 operator
→ 上传/生成 SSH 密钥(私钥加密存储) → 添加服务器 driver=ssh → 连通测试(真实延迟/TOFU 指纹)
→ 添加 Git 仓库 + 凭证 → 扫描(真实 clone，真实 commit/分支/构建命令)
→ 配置 deploy_config(部署路径/重启命令/健康检查 URL)
→ 发布：真实 clone→build(流式日志)→tar+SFTP→symlink 切换→远程重启→HTTP 探活
   (prod 仍需 428 二次确认；operator 发起 + admin 审批流程不变)
→ 发布历史 → 一键回滚(切 symlink) → 健康检查失败自动回退
→ 开启自动更新：webhook/轮询发现新 commit → 自动走审批/发布
→ 配置文件改密文(加密存储) → 下发到目标机
→ 终端(SSH PTY)排查 → 会话录制
→ 全程审计可查
```

---

## 实施阶段（每阶段独立可合并、系统始终可运行）

| 阶段 | 内容 | 工作量 | 验收标准 |
|---|---|---|---|
| 1 | 认证体系（模块一） | 2~3 天 | 未登录全部 401；角色不可自助切换；登录失败限流；审计含 login 记录；现有测试用 CICD_DEV_AUTH 通过 |
| 2 | SSH 基础层（模块二 + 密钥加密部分） | 2~3 天 | 接入一台真机：连通测试返回真实延迟；密钥指纹真实；TOFU 生效 |
| 3 | 引擎真实步骤（模块三） | 4~5 天 | 对真机完成端到端发布与回滚；浏览器实时看到真实构建日志；健康检查失败自动回退 |
| 4 | 调度器 + Webhook（模块六、七） | 2 天 | push 代码后 30s 内自动创建发布任务；扫描出真实 commit |
| 5 | 终端 PTY（模块四） | 2~3 天 | xterm.js 全交互终端 + 会话录制回放 |
| 6 | 密文加密收尾 + 配置下发 + TLS + 备份（模块五、八、九） | 2~3 天 | DB 内无明文私钥/配置；配置可下发生效；HTTPS 访问 |

总计约 3 周。关键风险：① 目标机环境差异（systemd/pm2/docker 的重启命令差异 → 用
deploy_config 自由文本命令吸收）；② 构建环境污染（多项目共用控制台机 → 阶段 3 之后可加
Docker 构建隔离）；③ 私钥安全（master key 务必走环境注入，不进镜像/仓库）。
