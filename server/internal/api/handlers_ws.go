package api

import (
	"context"
	"encoding/json"
	"net/http"
	"time"

	"github.com/go-chi/chi/v5"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/policy"
	"igame.github.com/cicd/server/internal/rbac"
	"igame.github.com/cicd/server/internal/reqctx"
	"igame.github.com/cicd/server/internal/store"
	"igame.github.com/cicd/server/internal/ws"
)

// GET /ws/jobs/{jobId} — live step/log stream with seq-based reconnect backfill.
func (s *Server) handleJobWS(w http.ResponseWriter, r *http.Request) {
	id := chi.URLParam(r, "jobId")
	job, err := s.Store.GetJob(r.Context(), id)
	if err != nil {
		http.Error(w, "job not found", http.StatusNotFound)
		return
	}
	sinceSeq := queryInt64(r, "sinceSeq")

	client, err := ws.Upgrade(w, r)
	if err != nil {
		return
	}
	defer client.Close()

	// Subscribe BEFORE backfilling so live frames during backfill are not lost
	// (the client dedupes by seq).
	sub := s.Hub.Subscribe("job:" + id)
	defer s.Hub.Unsubscribe("job:"+id, sub)

	go client.WritePump()
	go client.ReadPump(nil) // drain inbound to detect close/pong

	ctx := context.Background()
	steps, _ := s.Store.ListSteps(ctx, id)
	client.SendFrame("snapshot", 0, map[string]any{"job": job, "steps": steps})
	if logs, err := s.Store.ListJobLogs(ctx, id, sinceSeq, 0); err == nil {
		for i := range logs {
			client.SendFrame("log", logs[i].Seq, logs[i])
		}
	}
	client.SendFrame("backfill_complete", 0, nil)

	for {
		select {
		case <-client.Closed():
			return
		case msg, ok := <-sub.C():
			if !ok {
				return
			}
			if !client.Send(msg) {
				return
			}
		}
	}
}

type terminalInbound struct {
	Type    string `json:"type"`
	Command string `json:"command"`
}

// GET /ws/terminal/{serverId} — per-server shell. driver=ssh servers get a real
// PTY bridge (handlers_terminal_ssh.go); mock servers keep the simulated
// sandbox where dangerous commands are blocked (all roles) and audited. The
// role comes exclusively from the authenticated request context (cookie
// session, or X-Role/query under DevAuth).
func (s *Server) handleTerminalWS(w http.ResponseWriter, r *http.Request) {
	serverID := chi.URLParam(r, "serverId")
	srv, err := s.Store.GetServer(r.Context(), serverID)
	if err != nil {
		http.Error(w, "server not found", http.StatusNotFound)
		return
	}
	if srv.Driver == "ssh" {
		s.handleSSHTerminalWS(w, r, srv)
		return
	}
	role := reqctx.Role(r.Context())

	client, err := ws.Upgrade(w, r)
	if err != nil {
		return
	}
	defer client.Close()
	go client.WritePump()

	ctx := context.Background()
	sess, err := s.Store.GetOrCreateTerminalSession(ctx, serverID)
	if err != nil {
		return
	}
	cwd := sess.Cwd
	seq, _ := s.Store.MaxTerminalSeq(ctx, sess.ID)

	if hist, err := s.Store.ListTerminalHistory(ctx, sess.ID, 0, 200); err == nil {
		for i := range hist {
			client.SendFrame("history", hist[i].Seq, hist[i])
		}
	}
	client.SendFrame("ready", 0, map[string]any{"cwd": cwd, "serverId": serverID})
	s.Audit.Write(reqctx.WithRole(ctx, role), audit.Params{Action: rbac.TerminalOpen, TargetType: "server", TargetID: serverID})

	// ReadPump blocks until the socket closes; the callback runs single-threaded.
	client.ReadPump(func(data []byte) {
		var msg terminalInbound
		if err := json.Unmarshal(data, &msg); err != nil {
			return
		}
		switch msg.Type {
		case "hello":
			return
		case "input":
		default:
			return
		}
		cmd := msg.Command
		seq++
		actx := reqctx.WithRole(ctx, role)
		if res := policy.Check(cmd); res.Blocked {
			_ = s.Store.AppendTerminalHistory(ctx, &store.TerminalHistory{SessionID: sess.ID, ServerID: serverID,
				Seq: seq, Command: cmd, Output: res.Message, Blocked: true, Role: role})
			s.Audit.Write(actx, audit.Params{Action: "terminal.cmd.blocked", TargetType: "server", TargetID: serverID,
				Outcome: audit.Blocked, Reason: res.Message, Meta: cmd})
			client.SendFrame("blocked", seq, map[string]any{"command": cmd, "message": res.Message})
			return
		}
		out := s.Terminal.Run(serverID, cwd, cmd)
		cwd = out.Cwd
		_ = s.Store.UpdateTerminalCwd(ctx, sess.ID, cwd)
		_ = s.Store.AppendTerminalHistory(ctx, &store.TerminalHistory{SessionID: sess.ID, ServerID: serverID,
			Seq: seq, Command: cmd, Output: out.Output, Role: role})
		client.SendFrame("output", seq, map[string]any{"command": cmd, "output": out.Output, "cwd": cwd, "isError": out.IsError})
	})
}

// GET /ws/logs — multiplexed live tail of app/deploy/audit logs, each with an
// independent id cursor. Without explicit cursors the tail starts at "now"
// (history is loaded via the REST endpoints).
func (s *Server) handleLogsWS(w http.ResponseWriter, r *http.Request) {
	appSince := queryInt64(r, "appSince")
	deploySince := queryInt64(r, "deploySince")
	auditSince := queryInt64(r, "auditSince")

	client, err := ws.Upgrade(w, r)
	if err != nil {
		return
	}
	defer client.Close()
	go client.WritePump()
	go client.ReadPump(nil)

	ctx := context.Background()
	if appSince == 0 && deploySince == 0 && auditSince == 0 {
		if a, d, au, err := s.Store.MaxLogIDs(ctx); err == nil {
			appSince, deploySince, auditSince = a, d, au
		}
	}
	ticker := time.NewTicker(time.Second)
	defer ticker.Stop()
	for {
		select {
		case <-client.Closed():
			return
		case <-ticker.C:
			if logs, err := s.Store.ListAppLogs(ctx, store.LogFilter{SinceID: appSince, Limit: 100}); err == nil {
				for i := range logs {
					client.SendFrame("app", logs[i].ID, logs[i])
					appSince = logs[i].ID
				}
			}
			if logs, err := s.Store.ListDeployLogs(ctx, store.LogFilter{SinceID: deploySince, Limit: 100}); err == nil {
				for i := range logs {
					client.SendFrame("deploy", logs[i].ID, logs[i])
					deploySince = logs[i].ID
				}
			}
			if logs, err := s.Store.ListAudit(ctx, store.AuditFilter{SinceID: auditSince, Limit: 100}); err == nil {
				for i := range logs {
					client.SendFrame("audit", logs[i].ID, logs[i])
					auditSince = logs[i].ID
				}
			}
		}
	}
}
