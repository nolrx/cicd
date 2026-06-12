# CLAUDE.md

This file provides guidance to Claude Code (claude.ai/code) when working with code in this repository.

## What this is

A locally-runnable CI/CD management console: Go + SQLite backend (`server/`), React + TypeScript SPA (`web/`). All "remote/production" behavior (SSH, deploys, terminals) is **simulated but stateful** — real state machines persisted to SQLite, real directories created under `data/runtime/`, real fixture repos scanned under `data/fixtures/`. Nothing actually talks to remote servers. UI text and server error messages are in Chinese.

## Commands

```bash
make dev-server      # backend on :8080 (go run, serves API only)
make dev-web         # Vite dev server on :5173 (proxies /api, /ws, /healthz to :8080)
make test            # cd server && go test ./...
make build           # prod: npm build → copy dist into webembed → go build -tags prod → server/bin/cicd-api
make clean           # removes bins, dist, and the SQLite db

# single Go test
cd server && go test ./internal/engine/ -run TestName

# frontend typecheck (no frontend test suite exists)
cd web && npm run typecheck     # or npm run build (typecheck + vite build)
```

Requires Go 1.22+ and Node 18+. SQLite is pure Go (`modernc.org/sqlite`), no cgo/C compiler needed. First run auto-creates `data/` dirs, writes fixtures, migrates, and seeds demo data (servers, repos, configs, release history).

## Architecture

### Dev vs prod serving (build tags)

`server/internal/webembed` has two implementations behind the `prod` build tag. Dev builds embed nothing (Vite serves the SPA and proxies to :8080); prod builds embed `webembed/dist`, which `make build` copies from `web/dist`. So the prod artifact is a single binary serving both API and SPA. Config comes from flags with `CICD_*` env fallbacks (`server/internal/config`).

### Job engine (`server/internal/engine`)

The core of the system. Jobs (release / rollback / auto_update / scan) run as step machines:

- Each job type has an ordered step plan in `plans.go` (release = 8 steps, rollback = 6, scan = 4). Steps emit log lines via `ex.emit` and simulate work with `ex.work()` (`stepDelay`, set to 0 in tests).
- **Job creation protocol**: handlers insert the job with status `"created"`, then call `Engine.Prepare()` which inserts the step rows and transitions to `"queued"` (or `"pending_approval"` for the approval flow). Workers can never claim a job before its step rows exist.
- A worker pool claims queued jobs from SQLite (`ClaimNextQueuedJob`) and persists every step/status transition, so browsers can reconnect and backfill.
- **Restart recovery** (`recoverOnBoot`): running non-scan jobs are failed with "因服务重启而中断"; running scans are re-queued. No phantom "running" state survives a restart — preserve this invariant.
- Step failure is data-driven: e.g. `restart_service` fails when the target server's `MockOutcome != "success"` (servers carry a configurable mock outcome: success / timeout / refused / auth_failed).

### WebSocket flow (`server/internal/ws`, `api/handlers_ws.go`, `web/src/hooks/`)

`ws.Hub` is a topic pub/sub (topics like `job:{id}`). Publishes are non-blocking — slow subscribers drop frames and recover via sequence-numbered backfill: the WS handler sends a `snapshot` frame on connect, then live `step`/`log`/`status`/`done` frames; the frontend (`useJobStream`) dedupes log lines by `seq`. Frame envelope is `{type, ts, seq, payload}`.

### RBAC (`server/internal/rbac`, `web/src/rbac.ts`)

The Go package is the single authoritative permission matrix (deny-list per role: admin denies nothing; operator can't approve/delete; viewer is read-only). `web/src/rbac.ts` mirrors the action strings **for UX gating only** — every check is enforced server-side via the `requireRole` middleware, which audits denials and returns 403. When adding an action, add it in both places.

### Authentication (`server/internal/auth`, `api/handlers_auth.go`, `api/middleware.go`)

Real login: local users (bcrypt) + token-backed sessions. The session cookie holds a random 256-bit token; only its SHA-256 hash is stored (`sessions.token_hash`). Mutating requests require the `X-CSRF-Token` header echoing the non-HttpOnly `cicd_csrf` cookie (double-submit). Login is rate-limited per (IP, username) and audited on success/denial. First boot creates an `admin` user from `CICD_ADMIN_PASSWORD` (or prints a generated password once). The last active admin cannot be deleted/demoted.

Role resolution (middleware.go): session cookie → user record → role. With `CICD_DEV_AUTH=true` (dev/tests only, refused in prod mode) a bare `X-Role` header (or `?role=` on WS) is trusted instead — this is how the original simulated-role tests still run. Audit entries record `actor_user` alongside `actor_role`.

### Server-side production confirmation

Mutating jobs targeting a production server require `confirm: true` + `confirmText` equal to the server name in the request body; otherwise the handler returns **428 Precondition Required** (`confirmProd` in `handlers_jobs.go`). This is deliberately server-enforced so curl can't bypass it — don't move it to the frontend.

### Terminal policy (`server/internal/policy`)

Blocks dangerous commands (`rm -rf` variants, shutdown/reboot, mkfs/dd, chmod 777, fork bombs) for **every role including admin**, after normalizing sudo/env prefixes and flag-parsing rm. Blocked commands are audited.

### API conventions (`server/internal/api`)

- Success responses: `{"data": ...}`; errors: `{"error": {code, message, details}}`. The frontend's fetch wrapper (`web/src/api/http.ts`) unwraps this envelope and throws typed `ApiError`.
- Request bodies are decoded with `DisallowUnknownFields`.
- `store.ErrNotFound` → 404 via `handleStoreErr`.
- HTTP concerns live in `api/`; domain logic lives in `engine`/`scanner`/`configfile`/`secret`/`policy`/`terminal`/`rbac`/`audit`.

### Store (`server/internal/store`)

All SQLite access, one file per domain (servers, repos, jobs, steps, configs, audit, ...). Multi-row writes go through `withTx`. Migrations are embedded, forward-only SQL files in `store/migrations/`. IDs are prefixed base32 strings from `store.NewID("srv")` etc. Seed data and fixture-repo writing (`EnsureFixtures`) also live here and are idempotent.

### Audit

Sensitive actions (releases, rollbacks, deletes, config plaintext reveals, blocked terminal commands, approvals, RBAC denials) are written via `audit.Auditor`. When adding a privileged operation, write an audit entry on both success and denial paths.
