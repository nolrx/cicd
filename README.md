# CICD 管理控制台

本地可运行的 CI/CD 管理系统：React + TypeScript 前端，Go + SQLite 后端。所有"远程/生产"行为均为**有状态模拟**——每个动作有真实状态机、分步实时日志、成功/失败分支，全部持久化到 SQLite；本地目录真实创建，fixture 仓库真实扫描。

## 功能

- **服务器管理**：CRUD、标签、环境（生产/预发/开发）、可配置模拟结果的连接测试（成功 / SSH 超时 / 拒绝 / 认证失败）、资源目录检查与创建（真实落盘到 `data/runtime/servers/{id}/`）。
- **仓库扫描**：添加 Git 仓库 URL，扫描本地 fixture（`data/fixtures/`），识别 package.json / go.mod / Dockerfile / *.yaml，得出项目类型、分支、commit、构建命令；扫描有进度、实时日志、成功/失败。
- **发布 / 自动更新 / 回滚**：8 步发布状态机（权限→拉取→依赖→构建→同步→重启→健康检查→记录历史），WebSocket 实时推送步骤与日志；自动更新支持"模拟新提交"+ 审批流；从发布历史一键回滚；**生产环境操作强制二次确认（服务端 428，curl 也绕不过）**。
- **配置管理**：扫描 yaml/.env、编辑、保存版本、diff、回滚；敏感字段自动识别并脱敏（`******`），查看明文需权限且记审计。
- **网页终端**：按服务器隔离的模拟 Shell（pwd/ls/cd/git status/npm run build/pm2 status），cwd 与历史持久化；`rm -rf`、`shutdown`、`reboot`、`chmod 777` 等高危命令被策略拦截并写审计（对所有角色生效）。
- **权限与审计**：Admin / Operator / Viewer 三角色，服务端强制 RBAC；发布、回滚、删除、明文查看、终端拦截、审批等全部写入审计日志。
- **日志中心**：应用 / 部署 / 审计三栏，实时流、暂停/恢复、关键字搜索高亮。

## 运行

要求：Go 1.22+、Node 18+。SQLite 驱动为纯 Go 实现（modernc.org/sqlite），无需 C 编译器。

### 开发模式（两个进程）

```bash
# 终端 1：后端 (:8080)
make dev-server

# 终端 2：前端 (:5173，代理 /api 与 /ws 到后端)
cd web && npm install   # 首次
make dev-web
```

打开 http://localhost:5173 。

### 生产模式（单二进制）

```bash
make build
./server/bin/cicd-api -prod -data data -db data/cicd.db
```

打开 http://localhost:8080 ，Go 同时托管 API 与前端静态资源。

### 测试

```bash
make test            # go test ./...
cd web && npm run build   # 前端类型检查 + 构建
```

## 目录结构

```
server/   Go 后端（cmd/api 入口；internal/{store,engine,api,ws,scanner,configfile,secret,policy,terminal,rbac,audit}）
web/      React 前端（Vite + TS + Tailwind + TanStack Query）
data/     SQLite 数据库、fixture 仓库、运行时目录（runtime/ 为真实创建的目录）
```

## 预置数据（首次启动自动 seed）

- 服务器：`prod-web-01`（连接测试成功）、`staging-api-02`（SSH timeout）、`dev-box-03`。
- 仓库：`shop-web`(node)、`billing-svc`(go，含两条发布历史可回滚)、`edge-proxy`(docker)、`infra-config`(yaml)。
- 配置：`prod-web-01` 下 `shared/config/app.yaml` 与 `database.env`（含脱敏密钥）。
- 自动更新策略：`shop-web`（默认关闭、需审批）。

## 验收清单（约 10 分钟）

1. 服务器页：新增 2 台服务器并测试连接 → 一台在线、一台显示 "SSH timeout"。
2. 目录弹窗：添加 releases/logs/backups → 检查（缺失）→ 创建 → 状态变"存在"，`data/runtime/servers/{id}/` 下真实出现。
3. 仓库页：添加仓库（fixture 填 `edge-proxy`）→ 扫描 → 看到进度日志与类型/分支/commit/构建命令；fixture 填不存在的目录 → 扫描失败。
4. 仓库详情：选服务器发起发布 → 任务页 8 步逐步执行、日志实时滚动 → 成功后发布历史新增一条"当前"。
5. 自动更新：开启 + 选服务器保存 → 模拟新提交 → 任务进入"待审批" → 切 Admin 审批 → 自动执行发布。
6. 配置页：扫描配置 → 编辑 yaml/.env → 保存版本 → 选两个版本看 diff → 回滚旧版本；密码字段显示 `******`，Viewer 点"查看明文"被 403。
7. 终端页：pwd / ls / cd releases / git status / npm run build / pm2 status 输出合理；`rm -rf /` 被拦截，审计日志出现"拦截高危命令"。
8. 日志页：三栏切换、搜索 `error` 高亮、暂停/恢复实时流。
9. 仓库详情：从历史记录回滚（生产服务器需输入服务器名确认）→ 版本回退。
10. 切到 Viewer：发布/删除/明文/危险命令均被拦截且有审计。
11. 重启后端 / 刷新页面：数据全在；运行中被打断的任务标记为"失败（因服务重启而中断）"，不会出现幽灵运行态。
