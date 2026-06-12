package api

import (
	"net/http"
	"strconv"

	"github.com/go-chi/chi/v5"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/rbac"
)

// listRecordings returns a server's PTY session recordings, newest first.
func (s *Server) listRecordings(w http.ResponseWriter, r *http.Request) {
	serverID := chi.URLParam(r, "id")
	if _, err := s.Store.GetServer(r.Context(), serverID); handleStoreErr(w, err) {
		return
	}
	limit, _ := strconv.Atoi(r.URL.Query().Get("limit"))
	recs, err := s.Store.ListTerminalRecordings(r.Context(), serverID, limit)
	if handleStoreErr(w, err) {
		return
	}
	writeJSON(w, http.StatusOK, recs)
}

// getRecordingFrames returns a recording's full frame list for replay. Viewing
// a session recording exposes everything typed/displayed, so it is audited.
func (s *Server) getRecordingFrames(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "id")
	frames, err := s.Store.GetRecordingFrames(r.Context(), id)
	if handleStoreErr(w, err) {
		return
	}
	s.Audit.Write(r.Context(), audit.Params{Action: rbac.TerminalReplay, TargetType: "recording", TargetID: id})
	writeJSON(w, http.StatusOK, frames)
}
