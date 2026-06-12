package api

import (
	"context"
	"net/http"
	"path/filepath"
	"time"

	"github.com/go-chi/chi/v5"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/rbac"
	"igame.github.com/cicd/server/internal/remote"
	"igame.github.com/cicd/server/internal/scanner"
	"igame.github.com/cicd/server/internal/store"
)

func (s *Server) listServers(w http.ResponseWriter, r *http.Request) {
	servers, err := s.Store.ListServers(r.Context())
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, servers)
}

type serverInput struct {
	Name          string   `json:"name"`
	Host          string   `json:"host"`
	Port          int      `json:"port"`
	Environment   string   `json:"environment"`
	Tags          []string `json:"tags"`
	Driver        string   `json:"driver"`   // mock | ssh (empty keeps current / defaults to mock)
	Username      string   `json:"username"` // ssh login user
	MockOutcome   string   `json:"mockOutcome"`
	MockLatencyMs int      `json:"mockLatencyMs"`
	SSHKeyID      string   `json:"sshKeyId"`
}

func validDriver(d string) bool { return d == "" || d == "mock" || d == "ssh" }

// validateSSHKeyRef checks a non-empty sshKeyId references an existing key.
// Returns false after writing a 400 when it doesn't.
func (s *Server) validateSSHKeyRef(w http.ResponseWriter, r *http.Request, keyID string) bool {
	if keyID == "" {
		return true
	}
	if _, err := s.Store.GetSSHKey(r.Context(), keyID); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "指定的 SSH 密钥不存在")
		return false
	}
	return true
}

func (s *Server) createServer(w http.ResponseWriter, r *http.Request) {
	var in serverInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "无效的请求体")
		return
	}
	if in.Name == "" || in.Host == "" || in.Environment == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "name/host/environment 必填")
		return
	}
	if !validDriver(in.Driver) {
		writeError(w, http.StatusBadRequest, "bad_request", "driver 只能是 mock 或 ssh")
		return
	}
	if in.Driver == "ssh" && in.SSHKeyID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "ssh 模式必须绑定 SSH 密钥")
		return
	}
	if !s.validateSSHKeyRef(w, r, in.SSHKeyID) {
		return
	}
	sv := &store.Server{
		Name: in.Name, Host: in.Host, Port: in.Port, Environment: in.Environment,
		Tags: store.StringSlice(in.Tags), Driver: in.Driver, Username: in.Username,
		MockOutcome: in.MockOutcome, MockLatencyMs: in.MockLatencyMs,
		SSHKeyID: in.SSHKeyID,
	}
	if err := s.Store.CreateServer(r.Context(), sv); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.ServerCreate, TargetType: "server", TargetID: sv.ID, After: sv.Name})
	writeJSON(w, http.StatusCreated, sv)
}

func (s *Server) getServer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sv, err := s.Store.GetServer(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	dirs, err := s.Store.ListResourceDirs(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"server": sv, "dirs": dirs})
}

func (s *Server) updateServer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sv, err := s.Store.GetServer(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	var in serverInput
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "无效的请求体")
		return
	}
	if !validDriver(in.Driver) {
		writeError(w, http.StatusBadRequest, "bad_request", "driver 只能是 mock 或 ssh")
		return
	}
	if in.Driver == "ssh" && in.SSHKeyID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "ssh 模式必须绑定 SSH 密钥")
		return
	}
	if !s.validateSSHKeyRef(w, r, in.SSHKeyID) {
		return
	}
	sv.Name, sv.Host, sv.Environment = in.Name, in.Host, in.Environment
	sv.Port, sv.MockOutcome, sv.MockLatencyMs = in.Port, in.MockOutcome, in.MockLatencyMs
	sv.Tags = store.StringSlice(in.Tags)
	sv.Driver, sv.Username = in.Driver, in.Username
	sv.SSHKeyID = in.SSHKeyID
	if err := s.Store.UpdateServer(r.Context(), sv); handleStoreErr(w, err) {
		return
	}
	// Connection parameters may have changed; drop any pooled SSH client.
	if d, ok := s.Remote.SSH.(*remote.SSHDialer); ok {
		d.Invalidate(id)
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.ServerUpdate, TargetType: "server", TargetID: id})
	writeJSON(w, http.StatusOK, sv)
}

// resetHostKey clears the pinned TOFU host key so the next connection re-pins.
// Admin-only and audited: a changed host key may indicate a MITM or a rebuild.
func (s *Server) resetHostKey(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sv, err := s.Store.GetServer(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	if err := s.Store.SetServerHostKey(r.Context(), id, ""); handleStoreErr(w, err) {
		return
	}
	if d, ok := s.Remote.SSH.(*remote.SSHDialer); ok {
		d.Invalidate(id)
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.ServerUpdate, TargetType: "server", TargetID: id,
		Reason: "重置主机指纹", Before: sv.HostKey})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

func (s *Server) deleteServer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	if err := s.Store.DeleteServer(r.Context(), id); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.ServerDelete, TargetType: "server", TargetID: id})
	writeJSON(w, http.StatusOK, map[string]any{"ok": true})
}

// testServer performs a connection test: a real SSH dial + echo for driver=ssh
// servers, the configured mock outcome for driver=mock servers. Both paths go
// through the remote.Router so the behavior matches what the engine will do.
func (s *Server) testServer(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	sv, err := s.Store.GetServer(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}

	ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
	defer cancel()
	conn, dialErr := remote.DialServer(ctx, s.Remote, s.Store, sv)
	if dialErr == nil && sv.Driver == "ssh" {
		// verify we can actually execute, not just handshake
		if _, runErr := conn.Run(ctx, "echo ok", remote.RunOpts{Timeout: 10 * time.Second}); runErr != nil {
			dialErr = runErr
		}
	}
	status, lastErr := remote.StatusFor(dialErr)
	outcome := audit.Allowed
	if dialErr != nil {
		outcome = audit.Failed
	}
	if err := s.Store.SetServerStatus(r.Context(), id, status, lastErr); handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.ServerTest, TargetType: "server", TargetID: id,
		Outcome: outcome, Reason: lastErr})
	keyNote := ""
	if sv.SSHKeyID != "" {
		if k, err := s.Store.GetSSHKey(r.Context(), sv.SSHKeyID); err == nil {
			keyNote = "（密钥 " + k.Name + "）"
		}
	}
	_, _ = s.Store.InsertAppLog(r.Context(), levelFor(status), "ssh", id,
		"连接测试 "+sv.Name+keyNote+": "+status+pick(lastErr != "", " ("+lastErr+")", ""))
	sv, _ = s.Store.GetServer(r.Context(), id)
	writeJSON(w, http.StatusOK, sv)
}

// ---- resource dirs -------------------------------------------------------

func (s *Server) listDirs(w http.ResponseWriter, r *http.Request) {
	dirs, err := s.Store.ListResourceDirs(r.Context(), chi.URLParam(r, "id"))
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, dirs)
}

func (s *Server) createDir(w http.ResponseWriter, r *http.Request) {
	serverID := chi.URLParam(r, "id")
	var in struct {
		RelPath string `json:"relPath"`
		Purpose string `json:"purpose"`
	}
	if err := decodeJSON(r, &in); err != nil || in.RelPath == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "relPath 必填")
		return
	}
	d := &store.ResourceDir{ServerID: serverID, RelPath: in.RelPath, Purpose: in.Purpose, Status: "missing"}
	if err := s.Store.CreateResourceDir(r.Context(), d); handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusCreated, d)
}

func (s *Server) checkDir(w http.ResponseWriter, r *http.Request) {
	s.dirAction(w, r, false)
}

func (s *Server) createDirOnDisk(w http.ResponseWriter, r *http.Request) {
	s.dirAction(w, r, true)
}

// dirAction checks (and optionally creates) the directory on the real filesystem.
func (s *Server) dirAction(w http.ResponseWriter, r *http.Request, create bool) {
	serverID := chi.URLParam(r, "id")
	dirID := chi.URLParam(r, "dirId")
	d, err := s.Store.GetResourceDir(r.Context(), dirID)
	if handleStoreErr(w, err) {
		return
	}
	abs := filepath.Join(s.Cfg.RuntimeDir(), "servers", serverID, d.RelPath)

	var status scanner.DirStatus
	var msg string
	if create {
		status, msg = scanner.CreateDir(abs)
		s.Audit.Write(r.Context(), audit.Params{Action: rbac.DirCreate, TargetType: "dir", TargetID: dirID,
			Outcome: outcomeFor(status), Reason: msg, After: d.RelPath})
	} else {
		status, msg = scanner.CheckDir(abs)
	}
	if err := s.Store.SetResourceDirStatus(r.Context(), dirID, string(status), msg); handleStoreErr(w, err) {
		return
	}
	d, _ = s.Store.GetResourceDir(r.Context(), dirID)
	writeJSON(w, http.StatusOK, d)
}

func levelFor(status string) string {
	if status == "online" {
		return "info"
	}
	return "warn"
}

func outcomeFor(status scanner.DirStatus) string {
	if status == scanner.DirError {
		return audit.Failed
	}
	return audit.Allowed
}

func pick(cond bool, a, b string) string {
	if cond {
		return a
	}
	return b
}
