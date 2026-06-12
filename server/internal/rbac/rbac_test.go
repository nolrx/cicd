package rbac

import "testing"

func TestMatrix(t *testing.T) {
	cases := []struct {
		role, action string
		want         bool
	}{
		// admin can do everything
		{Admin, ServerDelete, true},
		{Admin, JobApprove, true},
		{Admin, ConfigReveal, true},
		// operator: deploys yes, approve/delete no
		{Operator, JobRelease, true},
		{Operator, JobRollback, true},
		{Operator, ConfigReveal, true},
		{Operator, ServerTest, true},
		{Operator, JobApprove, false},
		{Operator, ServerDelete, false},
		{Operator, RepoDelete, false},
		// keys: operator may upload/reveal but not delete
		{Admin, KeyDelete, true},
		{Operator, KeyCreate, true},
		{Operator, KeyReveal, true},
		{Operator, KeyDelete, false},
		{Viewer, KeyCreate, false},
		{Viewer, KeyReveal, false},
		{Viewer, KeyDelete, false},
		// viewer: read-only
		{Viewer, LogsView, true},
		{Viewer, AuditView, true},
		{Viewer, TerminalOpen, true},
		// user management: admin only
		{Admin, UserManage, true},
		{Operator, UserManage, false},
		{Viewer, UserManage, false},
		{Viewer, JobRelease, false},
		{Viewer, JobRollback, false},
		{Viewer, ServerDelete, false},
		{Viewer, ConfigReveal, false},
		{Viewer, ConfigEdit, false},
		{Viewer, ServerTest, false},
		{Viewer, RepoScan, false},
		// unknown role denied everything
		{"root", JobRelease, false},
	}
	for _, c := range cases {
		if got := Can(c.role, c.action); got != c.want {
			t.Errorf("Can(%s, %s) = %v, want %v", c.role, c.action, got, c.want)
		}
	}
}

func TestPermissionsCoversAllActions(t *testing.T) {
	p := Permissions(Viewer)
	if len(p) != len(AllActions()) {
		t.Fatalf("permissions map size %d != actions %d", len(p), len(AllActions()))
	}
}
