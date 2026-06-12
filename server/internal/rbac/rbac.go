// Package rbac defines the role/action permission matrix. It is the single
// authoritative source: the frontend only mirrors it for UX, every check here is
// enforced server-side.
package rbac

// Roles.
const (
	Admin    = "admin"
	Operator = "operator"
	Viewer   = "viewer"
)

// Actions. These strings double as stable identifiers shared with the frontend
// permission mirror and (where relevant) audit action prefixes.
const (
	ServerCreate     = "server.create"
	ServerUpdate     = "server.update"
	ServerDelete     = "server.delete"
	ServerTest       = "server.test"
	DirCreate        = "server.dir.create"
	KeyCreate        = "key.create"
	KeyDelete        = "key.delete"
	KeyReveal        = "key.reveal"
	RepoCreate       = "repo.create"
	RepoDelete       = "repo.delete"
	RepoScan         = "repo.scan"
	JobRelease       = "job.release"
	JobRollback      = "job.rollback"
	JobApprove       = "job.approve"
	JobReject        = "job.reject"
	JobCancel        = "job.cancel"
	AutoUpdateToggle = "autoupdate.toggle"
	SimulateCommit   = "autoupdate.simulate"
	DeployConfigEdit = "deployconfig.edit"
	ConfigEdit       = "config.edit"
	ConfigReveal     = "config.reveal"
	ConfigRollback   = "config.rollback"
	TerminalOpen     = "terminal.open"
	TerminalRun      = "terminal.run"
	TerminalSSH      = "terminal.ssh"    // interactive PTY on a real (ssh-driver) server
	TerminalReplay   = "terminal.replay" // view recorded PTY sessions
	LogsView         = "logs.view"
	AuditView        = "audit.view"
	UserManage       = "user.manage"
)

// AllActions lists every action in a stable order (used to expose the matrix).
func AllActions() []string {
	return []string{
		ServerCreate, ServerUpdate, ServerDelete, ServerTest, DirCreate,
		KeyCreate, KeyDelete, KeyReveal,
		RepoCreate, RepoDelete, RepoScan,
		JobRelease, JobRollback, JobApprove, JobReject, JobCancel,
		AutoUpdateToggle, SimulateCommit, DeployConfigEdit,
		ConfigEdit, ConfigReveal, ConfigRollback,
		TerminalOpen, TerminalRun, TerminalSSH, TerminalReplay,
		LogsView, AuditView, UserManage,
	}
}

// ValidRole reports whether r is a known role.
func ValidRole(r string) bool {
	return r == Admin || r == Operator || r == Viewer
}

// deny lists, per role, the actions that role may NOT perform. Everything not
// listed is allowed. Admin denies nothing. Operator cannot approve or delete.
// Viewer is read-only (plus role switching and read-only terminal viewing).
var deny = map[string]map[string]bool{
	Admin: {},
	Operator: {
		ServerDelete: true,
		RepoDelete:   true,
		JobApprove:   true,
		KeyDelete:    true,
		UserManage:   true,
	},
	Viewer: {
		ServerCreate: true, ServerUpdate: true, ServerDelete: true, ServerTest: true, DirCreate: true,
		KeyCreate: true, KeyDelete: true, KeyReveal: true,
		RepoCreate: true, RepoDelete: true, RepoScan: true,
		JobRelease: true, JobRollback: true, JobApprove: true, JobReject: true, JobCancel: true,
		AutoUpdateToggle: true, SimulateCommit: true, DeployConfigEdit: true,
		ConfigEdit: true, ConfigReveal: true, ConfigRollback: true,
		TerminalSSH: true, TerminalReplay: true,
		UserManage: true,
	},
}

// Can reports whether role may perform action.
func Can(role, action string) bool {
	if !ValidRole(role) {
		return false
	}
	return !deny[role][action]
}

// Permissions returns the full action->allowed map for a role (sent to the
// frontend so its UX mirror stays in sync with this matrix).
func Permissions(role string) map[string]bool {
	out := make(map[string]bool, len(AllActions()))
	for _, a := range AllActions() {
		out[a] = Can(role, a)
	}
	return out
}
