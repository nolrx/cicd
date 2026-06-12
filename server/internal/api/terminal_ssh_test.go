package api

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"

	"igame.github.com/cicd/server/internal/store"
)

func seedSSHServer(t *testing.T, st *store.Store, env string) *store.Server {
	t.Helper()
	srv := &store.Server{Name: "real-" + env, Host: "10.0.0.9", Port: 22, Environment: env,
		Driver: "ssh", Username: "deploy", Status: "unknown"}
	if err := st.CreateServer(context.Background(), srv); err != nil {
		t.Fatalf("create server: %v", err)
	}
	return srv
}

func TestRecordingEndpointsRBAC(t *testing.T) {
	s, st := testServer(t)
	h := s.Router()
	srv := seedSSHServer(t, st, "dev")

	// seed one recording with frames
	recID, err := st.StartTerminalRecording(context.Background(), srv.ID, "alice", "admin")
	if err != nil {
		t.Fatalf("start recording: %v", err)
	}
	_ = st.AppendRecordingFrame(context.Background(), recID, 1, 10, "out", "aGVsbG8=")
	_ = st.FinishTerminalRecording(context.Background(), recID)

	// viewer is denied (terminal.replay)
	rec := do(t, h, "GET", "/api/servers/"+srv.ID+"/recordings", "viewer", nil)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("viewer recordings: want 403, got %d", rec.Code)
	}

	// operator can list and replay
	rec = do(t, h, "GET", "/api/servers/"+srv.ID+"/recordings", "operator", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("operator recordings: want 200, got %d: %s", rec.Code, rec.Body.String())
	}
	var listResp struct {
		Data []store.TerminalRecording `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &listResp); err != nil || len(listResp.Data) != 1 {
		t.Fatalf("recordings list: %v %s", err, rec.Body.String())
	}
	if listResp.Data[0].ActorUser != "alice" {
		t.Fatalf("actor user: %+v", listResp.Data[0])
	}

	rec = do(t, h, "GET", "/api/recordings/"+recID+"/frames", "operator", nil)
	if rec.Code != http.StatusOK {
		t.Fatalf("frames: want 200, got %d", rec.Code)
	}
	var framesResp struct {
		Data []store.TerminalRecordingFrame `json:"data"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &framesResp); err != nil || len(framesResp.Data) != 1 {
		t.Fatalf("frames list: %v %s", err, rec.Body.String())
	}
	if framesResp.Data[0].Data != "aGVsbG8=" || framesResp.Data[0].Stream != "out" {
		t.Fatalf("frame fields: %+v", framesResp.Data[0])
	}

	// replay is audited
	entries, err := st.ListAudit(context.Background(), store.AuditFilter{Action: "terminal.replay"})
	if err != nil || len(entries) == 0 {
		t.Fatalf("terminal.replay audit entry missing: %v", err)
	}

	// unknown recording -> 404
	rec = do(t, h, "GET", "/api/recordings/trec_nope/frames", "admin", nil)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("missing recording: want 404, got %d", rec.Code)
	}
}
