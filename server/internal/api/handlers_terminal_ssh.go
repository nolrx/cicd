package api

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"time"

	"igame.github.com/cicd/server/internal/audit"
	"igame.github.com/cicd/server/internal/rbac"
	"igame.github.com/cicd/server/internal/remote"
	"igame.github.com/cicd/server/internal/reqctx"
	"igame.github.com/cicd/server/internal/store"
	"igame.github.com/cicd/server/internal/ws"
)

// sshTermInbound is one browser→server frame on a PTY terminal socket.
type sshTermInbound struct {
	Type string `json:"type"`           // data | resize
	Data string `json:"data,omitempty"` // base64 keystrokes
	Cols int    `json:"cols,omitempty"`
	Rows int    `json:"rows,omitempty"`
}

// handleSSHTerminalWS bridges a real SSH PTY to the browser (xterm.js) with
// full session recording. Layered security model (the policy regex cannot
// reliably filter a character stream):
//
//  1. console layer — viewers are denied; prod servers require an explicit
//     confirm=<serverName> query param; open/close are audited.
//  2. target layer — the deploy user + sudoers whitelist (ops convention).
//  3. audit layer — every input/output chunk is recorded for replay.
func (s *Server) handleSSHTerminalWS(w http.ResponseWriter, r *http.Request, srv *store.Server) {
	role := reqctx.Role(r.Context())
	// identity-preserving background context: the request context dies with the
	// socket, but the final audit + recording writes must still carry the actor.
	actx := reqctx.WithRole(context.Background(), role)
	actx = reqctx.WithUser(actx, reqctx.UserID(r.Context()), reqctx.Username(r.Context()))
	actx = reqctx.WithIP(actx, reqctx.IP(r.Context()))

	deny := func(action, code, msg string) {
		s.Audit.Write(actx, audit.Params{Action: action, TargetType: "server", TargetID: srv.ID,
			Outcome: audit.Denied, Reason: msg})
		// upgrade anyway so the frontend can render the reason, then close.
		if client, err := ws.Upgrade(w, r); err == nil {
			go client.WritePump()
			client.SendFrame("error", 0, map[string]any{"code": code, "message": msg})
			time.Sleep(100 * time.Millisecond) // let the frame flush
			client.Close()
		}
	}

	if !rbac.Can(role, rbac.TerminalSSH) {
		deny(rbac.TerminalSSH, "forbidden", "当前角色（"+role+"）无权使用 SSH 终端")
		return
	}
	if srv.Environment == "prod" && r.URL.Query().Get("confirm") != srv.Name {
		deny(rbac.TerminalSSH, "confirmation_required", "生产环境终端需要二次确认（输入服务器名称）")
		return
	}

	cols, rows := int(queryInt64(r, "cols")), int(queryInt64(r, "rows"))

	client, err := ws.Upgrade(w, r)
	if err != nil {
		return
	}
	defer client.Close()
	go client.WritePump()

	conn, err := remote.DialServer(r.Context(), s.Remote, s.Store, srv)
	if err != nil {
		_, msg := remote.StatusFor(err)
		client.SendFrame("error", 0, map[string]any{"code": "dial_failed", "message": "连接失败: " + msg})
		s.Audit.Write(actx, audit.Params{Action: rbac.TerminalSSH, TargetType: "server", TargetID: srv.ID,
			Outcome: audit.Failed, Reason: msg})
		time.Sleep(100 * time.Millisecond)
		return
	}
	stream, err := conn.Shell(r.Context(), remote.PtyConfig{Term: "xterm-256color", Cols: cols, Rows: rows})
	if err != nil {
		client.SendFrame("error", 0, map[string]any{"code": "shell_failed", "message": "PTY 申请失败: " + err.Error()})
		time.Sleep(100 * time.Millisecond)
		return
	}
	defer stream.Close()

	recID, recErr := s.Store.StartTerminalRecording(actx, srv.ID, reqctx.Username(r.Context()), role)
	if recErr != nil {
		recID = "" // recording is best-effort; the session still runs
	}
	start := time.Now()
	var recSeq int64
	record := func(streamName string, chunk []byte) {
		if recID == "" {
			return
		}
		recSeq++
		_ = s.Store.AppendRecordingFrame(actx, recID, recSeq, time.Since(start).Milliseconds(),
			streamName, base64.StdEncoding.EncodeToString(chunk))
	}

	s.Audit.Write(actx, audit.Params{Action: rbac.TerminalSSH, TargetType: "server", TargetID: srv.ID,
		Reason: "SSH 终端会话开始", Meta: recID})
	client.SendFrame("ready", 0, map[string]any{"serverId": srv.ID, "recordingId": recID})

	// PTY → browser pump. A slow/full client queue closes the session rather
	// than silently corrupting the terminal byte stream.
	go func() {
		buf := make([]byte, 8192)
		for {
			n, err := stream.Read(buf)
			if n > 0 {
				chunk := buf[:n]
				record("out", chunk)
				if !client.SendFrame("data", 0, map[string]any{"data": base64.StdEncoding.EncodeToString(chunk)}) {
					client.Close()
					return
				}
			}
			if err != nil {
				client.SendFrame("exit", 0, nil)
				time.Sleep(100 * time.Millisecond)
				client.Close()
				return
			}
		}
	}()

	// browser → PTY pump (blocks until the socket closes).
	client.ReadPump(func(data []byte) {
		var msg sshTermInbound
		if err := json.Unmarshal(data, &msg); err != nil {
			return
		}
		switch msg.Type {
		case "data":
			raw, err := base64.StdEncoding.DecodeString(msg.Data)
			if err != nil || len(raw) == 0 {
				return
			}
			record("in", raw)
			_, _ = stream.Write(raw)
		case "resize":
			if rz, ok := stream.(remote.Resizer); ok && msg.Cols > 0 && msg.Rows > 0 {
				_ = rz.Resize(msg.Cols, msg.Rows)
			}
		}
	})

	if recID != "" {
		_ = s.Store.FinishTerminalRecording(actx, recID)
	}
	s.Audit.Write(actx, audit.Params{Action: "terminal.ssh.close", TargetType: "server", TargetID: srv.ID,
		Reason: "SSH 终端会话结束", Meta: recID})
}
