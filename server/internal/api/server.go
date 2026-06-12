// Package api wires the REST + WebSocket HTTP surface. All HTTP concerns
// (routing, middleware, response envelopes, handlers) live here; domain logic
// lives in the engine/scanner/configfile/secret/policy/terminal/rbac/audit
// packages.
package api

import (
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"
	chimw "github.com/go-chi/chi/v5/middleware"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/auth"
	"igame.github.com/cicd/server/internal/config"
	"igame.github.com/cicd/server/internal/configfile"
	"igame.github.com/cicd/server/internal/engine"
	"igame.github.com/cicd/server/internal/rbac"
	"igame.github.com/cicd/server/internal/remote"
	"igame.github.com/cicd/server/internal/store"
	"igame.github.com/cicd/server/internal/terminal"
	"igame.github.com/cicd/server/internal/ws"
)

// Server holds the dependencies shared by all handlers.
type Server struct {
	Store        *store.Store
	Audit        *audit.Auditor
	Cfg          config.Config
	Hub          *ws.Hub
	Engine       *engine.Engine
	Configs      *configfile.Scanner
	Terminal     *terminal.Engine
	Remote         *remote.Router
	LoginLimiter   *auth.LoginLimiter
	WebhookLimiter *auth.LoginLimiter // per-repo webhook rate limit
	Version        string
}

// NewServer constructs an API server. The hub and engine are created by main so
// it can manage the engine lifecycle.
func NewServer(st *store.Store, cfg config.Config, hub *ws.Hub, eng *engine.Engine) *Server {
	return &Server{
		Store:        st,
		Audit:        audit.New(st),
		Cfg:          cfg,
		Hub:          hub,
		Engine:       eng,
		Configs:        configfile.New(st, cfg.RuntimeDir()),
		Terminal:       terminal.New(cfg.RuntimeDir()),
		Remote:         eng.Remote(), // share the engine's SSH pool + TOFU state
		LoginLimiter:   auth.NewLoginLimiter(5, time.Minute),
		WebhookLimiter: auth.NewLoginLimiter(30, time.Minute),
		Version:      "dev",
	}
}

// Router builds the HTTP handler with the full middleware chain and routes.
func (s *Server) Router() http.Handler {
	r := chi.NewRouter()
	r.Use(chimw.Recoverer)
	r.Use(s.requestContext)

	r.Get("/healthz", s.handleHealth)

	r.Route("/api", func(r chi.Router) {
		// public: login is rate-limited internally; webhooks are HMAC-verified.
		r.Post("/auth/login", s.handleLogin)
		r.Post("/webhooks/git/{repoId}", s.gitWebhook)

		r.Group(func(r chi.Router) {
			r.Use(s.requireAuth)

			r.Get("/auth/me", s.handleMe)
			r.Post("/auth/logout", s.handleLogout)
			r.Post("/auth/password", s.handleChangePassword)

			// user management (admin only)
			r.Get("/users", s.requireRole(rbac.UserManage, s.listUsers))
			r.Post("/users", s.requireRole(rbac.UserManage, s.createUser))
			r.Put("/users/{id}", s.requireRole(rbac.UserManage, s.updateUser))
			r.Delete("/users/{id}", s.requireRole(rbac.UserManage, s.deleteUser))

			s.mountResourceRoutes(r)
		})
	})

	r.Route("/ws", func(r chi.Router) {
		r.Use(s.requireWSAuth)
		r.Get("/jobs/{jobId}", s.handleJobWS)
		r.Get("/terminal/{serverId}", s.handleTerminalWS)
		r.Get("/logs", s.handleLogsWS)
	})

	s.mountSPA(r)
	return r
}

// mountResourceRoutes registers every authenticated resource endpoint.
func (s *Server) mountResourceRoutes(r chi.Router) {
	// servers
	r.Get("/servers", s.listServers)
	r.Post("/servers", s.requireRole(rbac.ServerCreate, s.createServer))
	r.Get("/servers/{id}", s.getServer)
	r.Put("/servers/{id}", s.requireRole(rbac.ServerUpdate, s.updateServer))
	r.Delete("/servers/{id}", s.requireRole(rbac.ServerDelete, s.deleteServer))
	r.Post("/servers/{id}/test", s.requireRole(rbac.ServerTest, s.testServer))
	r.Post("/servers/{id}/reset-hostkey", s.requireRole(rbac.ServerDelete, s.resetHostKey))
	r.Get("/servers/{id}/recordings", s.requireRole(rbac.TerminalReplay, s.listRecordings))
	r.Get("/recordings/{id}/frames", s.requireRole(rbac.TerminalReplay, s.getRecordingFrames))
	r.Get("/servers/{id}/dirs", s.listDirs)
	r.Post("/servers/{id}/dirs", s.requireRole(rbac.DirCreate, s.createDir))
	r.Post("/servers/{id}/dirs/{dirId}/check", s.checkDir)
	r.Post("/servers/{id}/dirs/{dirId}/create", s.requireRole(rbac.DirCreate, s.createDirOnDisk))

	// ssh keys
	r.Get("/keys", s.listSSHKeys)
	r.Post("/keys", s.requireRole(rbac.KeyCreate, s.createSSHKey))
	r.Delete("/keys/{id}", s.requireRole(rbac.KeyDelete, s.deleteSSHKey))
	r.Get("/keys/{id}/reveal", s.requireRole(rbac.KeyReveal, s.revealSSHKey))

	// repos
	r.Get("/repos", s.listRepos)
	r.Post("/repos", s.requireRole(rbac.RepoCreate, s.createRepo))
	r.Get("/repos/{id}", s.getRepo)
	r.Delete("/repos/{id}", s.requireRole(rbac.RepoDelete, s.deleteRepo))
	r.Post("/repos/{id}/scan", s.requireRole(rbac.RepoScan, s.scanRepo))
	r.Get("/repos/{id}/scans", s.listScans)

	// jobs
	r.Get("/jobs", s.listJobs)
	r.Get("/jobs/{id}", s.getJob)
	r.Post("/jobs/release", s.requireRole(rbac.JobRelease, s.createRelease))
	r.Post("/jobs/rollback", s.requireRole(rbac.JobRollback, s.createRollback))
	r.Post("/jobs/{id}/approve", s.requireRole(rbac.JobApprove, s.approveJob))
	r.Post("/jobs/{id}/reject", s.requireRole(rbac.JobReject, s.rejectJob))
	r.Post("/jobs/{id}/cancel", s.requireRole(rbac.JobCancel, s.cancelJob))

	// projects (repo aliases)
	r.Get("/projects/{repoId}/history", s.projectHistory)
	r.Get("/projects/{repoId}/deploy-configs", s.listDeployConfigs)
	r.Put("/projects/{repoId}/deploy-configs", s.requireRole(rbac.DeployConfigEdit, s.upsertDeployConfig))
	r.Get("/projects/{repoId}/webhook", s.getWebhookStatus)
	r.Post("/projects/{repoId}/webhook", s.requireRole(rbac.AutoUpdateToggle, s.rotateWebhookSecret))
	r.Get("/projects/{repoId}/autoupdate", s.getAutoUpdate)
	r.Put("/projects/{repoId}/autoupdate", s.requireRole(rbac.AutoUpdateToggle, s.setAutoUpdate))
	r.Post("/projects/{repoId}/simulate-commit", s.requireRole(rbac.SimulateCommit, s.simulateCommit))

	// configs
	r.Post("/configs/scan", s.requireRole(rbac.ConfigEdit, s.scanConfigs))
	r.Get("/configs", s.listConfigs)
	r.Get("/configs/{id}", s.getConfig)
	r.Get("/configs/{id}/reveal", s.requireRole(rbac.ConfigReveal, s.revealConfig))
	r.Get("/configs/{id}/versions", s.listConfigVersions)
	r.Get("/configs/{id}/diff", s.diffConfig)
	r.Post("/configs/{id}/version", s.requireRole(rbac.ConfigEdit, s.saveConfigVersion))
	r.Post("/configs/{id}/rollback", s.requireRole(rbac.ConfigRollback, s.rollbackConfig))

	// logs + dashboard
	r.Get("/logs/app", s.appLogs)
	r.Get("/logs/deploy", s.deployLogs)
	r.Get("/logs/audit", s.auditLogs)
	r.Get("/dashboard/summary", s.dashboardSummary)
}

func (s *Server) handleHealth(w http.ResponseWriter, r *http.Request) {
	dbOK := s.Store.DB.PingContext(r.Context()) == nil
	status := http.StatusOK
	if !dbOK {
		status = http.StatusServiceUnavailable
	}
	writeJSON(w, status, map[string]any{"ok": dbOK, "version": s.Version, "dbOk": dbOK})
}
