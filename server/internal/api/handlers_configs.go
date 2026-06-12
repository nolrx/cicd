package api

import (
	"net/http"
	"os"
	"path/filepath"

	"github.com/go-chi/chi/v5"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/rbac"
	"igame.github.com/cicd/server/internal/reqctx"
	"igame.github.com/cicd/server/internal/secret"
	"igame.github.com/cicd/server/internal/store"
)

func versionView(v *store.ConfigVersion, format string, masked bool) map[string]any {
	content := v.Content
	if masked {
		content = secret.MaskContent(content, format, v.SecretPaths)
	}
	return map[string]any{
		"id": v.ID, "versionNo": v.VersionNo, "content": content, "secretPaths": v.SecretPaths,
		"authorRole": v.AuthorRole, "comment": v.Comment, "createdAt": v.CreatedAt,
	}
}

// scanConfigs walks a server's runtime dir for yaml/env files (synchronous).
func (s *Server) scanConfigs(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ServerID string `json:"serverId"`
	}
	_ = decodeJSON(r, &in)
	if in.ServerID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "serverId 必填")
		return
	}
	files, err := s.Configs.Scan(r.Context(), in.ServerID)
	if handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: "config.scan", TargetType: "server", TargetID: in.ServerID})
	writeJSON(w, http.StatusOK, files)
}

func (s *Server) listConfigs(w http.ResponseWriter, r *http.Request) {
	files, err := s.Store.ListConfigFiles(r.Context(), r.URL.Query().Get("serverId"))
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, files)
}

func (s *Server) getConfig(w http.ResponseWriter, r *http.Request) {
	cf, err := s.Store.GetConfigFile(r.Context(), chi.URLParam(r, "id"))
	if handleStoreErr(w, err) {
		return
	}
	cur, err := s.Store.GetCurrentConfigVersion(r.Context(), cf.ID)
	if err == store.ErrNotFound {
		writeJSON(w, http.StatusOK, map[string]any{"file": cf, "version": nil})
		return
	}
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{"file": cf, "version": versionView(cur, cf.Format, true)})
}

// revealConfig returns the current version's plaintext (operator/admin only, audited).
func (s *Server) revealConfig(w http.ResponseWriter, r *http.Request) {
	cf, err := s.Store.GetConfigFile(r.Context(), chi.URLParam(r, "id"))
	if handleStoreErr(w, err) {
		return
	}
	cur, err := s.Store.GetCurrentConfigVersion(r.Context(), cf.ID)
	if handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.ConfigReveal, TargetType: "config", TargetID: cf.ID,
		Reason: "revealed " + cf.RelPath})
	writeJSON(w, http.StatusOK, map[string]any{"file": cf, "version": versionView(cur, cf.Format, false)})
}

func (s *Server) listConfigVersions(w http.ResponseWriter, r *http.Request) {
	cf, err := s.Store.GetConfigFile(r.Context(), chi.URLParam(r, "id"))
	if handleStoreErr(w, err) {
		return
	}
	versions, err := s.Store.ListConfigVersions(r.Context(), cf.ID)
	if handleStoreErr(w, err) {
		return
	}
	out := make([]map[string]any, 0, len(versions))
	for i := range versions {
		out = append(out, versionView(&versions[i], cf.Format, true))
	}
	writeJSON(w, http.StatusOK, out)
}

func (s *Server) saveConfigVersion(w http.ResponseWriter, r *http.Request) {
	cf, err := s.Store.GetConfigFile(r.Context(), chi.URLParam(r, "id"))
	if handleStoreErr(w, err) {
		return
	}
	var in struct {
		Content string `json:"content"`
		Comment string `json:"comment"`
	}
	if err := decodeJSON(r, &in); err != nil {
		writeError(w, http.StatusBadRequest, "bad_request", "无效的请求体")
		return
	}
	v, err := s.persistConfigVersion(r, cf, in.Content, in.Comment)
	if handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.ConfigEdit, TargetType: "config", TargetID: cf.ID,
		After: "v" + itoa(v.VersionNo)})
	writeJSON(w, http.StatusOK, versionView(v, cf.Format, true))
}

func (s *Server) rollbackConfig(w http.ResponseWriter, r *http.Request) {
	cf, err := s.Store.GetConfigFile(r.Context(), chi.URLParam(r, "id"))
	if handleStoreErr(w, err) {
		return
	}
	var in struct {
		VersionID string `json:"versionId"`
	}
	if err := decodeJSON(r, &in); err != nil || in.VersionID == "" {
		writeError(w, http.StatusBadRequest, "bad_request", "versionId 必填")
		return
	}
	old, err := s.Store.GetConfigVersion(r.Context(), in.VersionID)
	if handleStoreErr(w, err) {
		return
	}
	v, err := s.persistConfigVersion(r, cf, old.Content, "rollback to v"+itoa(old.VersionNo))
	if handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.ConfigRollback, TargetType: "config", TargetID: cf.ID,
		Before: "v" + itoa(old.VersionNo), After: "v" + itoa(v.VersionNo)})
	writeJSON(w, http.StatusOK, versionView(v, cf.Format, true))
}

func (s *Server) diffConfig(w http.ResponseWriter, r *http.Request) {
	cf, err := s.Store.GetConfigFile(r.Context(), chi.URLParam(r, "id"))
	if handleStoreErr(w, err) {
		return
	}
	q := r.URL.Query()
	from, err := s.Store.GetConfigVersion(r.Context(), q.Get("from"))
	if handleStoreErr(w, err) {
		return
	}
	to, err := s.Store.GetConfigVersion(r.Context(), q.Get("to"))
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, map[string]any{
		"from": versionView(from, cf.Format, true),
		"to":   versionView(to, cf.Format, true),
	})
}

// persistConfigVersion writes a new version to the DB and back to disk so the
// scanner/terminal see consistent content. Values still equal to the mask
// placeholder are restored from the previous version, so saving the masked view
// never destroys secrets.
func (s *Server) persistConfigVersion(r *http.Request, cf *store.ConfigFile, content, comment string) (*store.ConfigVersion, error) {
	if prev, err := s.Store.GetCurrentConfigVersion(r.Context(), cf.ID); err == nil {
		content = secret.RestoreMasked(content, cf.Format, prev.Content)
	}
	paths := secret.Detect(content, cf.Format)
	v, err := s.Store.CreateConfigVersion(r.Context(), &store.ConfigVersion{
		ConfigFileID: cf.ID, Content: content, SecretPaths: store.StringSlice(paths),
		AuthorRole: reqctx.Role(r.Context()), Comment: comment,
	})
	if err != nil {
		return nil, err
	}
	abs := filepath.Join(s.Cfg.RuntimeDir(), "servers", cf.ServerID, cf.RelPath)
	if err := os.MkdirAll(filepath.Dir(abs), 0o755); err == nil {
		_ = os.WriteFile(abs, []byte(content), 0o644)
	}
	return v, nil
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	neg := n < 0
	if neg {
		n = -n
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	if neg {
		i--
		b[i] = '-'
	}
	return string(b[i:])
}
