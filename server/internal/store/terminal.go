package store

import (
	"context"
	"database/sql"
)

// GetOrCreateTerminalSession returns the persistent terminal session for a
// server, creating it (cwd "~") on first use.
func (s *Store) GetOrCreateTerminalSession(ctx context.Context, serverID string) (*TerminalSession, error) {
	var t TerminalSession
	err := s.DB.QueryRowContext(ctx, `SELECT id, server_id, cwd, created_at, updated_at FROM terminal_sessions WHERE server_id=?`, serverID).
		Scan(&t.ID, &t.ServerID, &t.Cwd, &t.CreatedAt, &t.UpdatedAt)
	if err == nil {
		return &t, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	t = TerminalSession{ID: NewID("term"), ServerID: serverID, Cwd: "~", CreatedAt: NowMillis(), UpdatedAt: NowMillis()}
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO terminal_sessions (id, server_id, cwd, created_at, updated_at) VALUES (?,?,?,?,?)`,
		t.ID, t.ServerID, t.Cwd, t.CreatedAt, t.UpdatedAt); err != nil {
		return nil, err
	}
	return &t, nil
}

// UpdateTerminalCwd persists the working directory for a session.
func (s *Store) UpdateTerminalCwd(ctx context.Context, sessionID, cwd string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE terminal_sessions SET cwd=?, updated_at=? WHERE id=?`, cwd, NowMillis(), sessionID)
	return err
}

// MaxTerminalSeq returns the highest history seq for a session (0 if none).
func (s *Store) MaxTerminalSeq(ctx context.Context, sessionID string) (int64, error) {
	var seq sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT MAX(seq) FROM terminal_history WHERE session_id=?`, sessionID).Scan(&seq)
	if err != nil {
		return 0, err
	}
	return seq.Int64, nil
}

// AppendTerminalHistory records one command + its output.
func (s *Store) AppendTerminalHistory(ctx context.Context, h *TerminalHistory) error {
	if h.Ts == 0 {
		h.Ts = NowMillis()
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO terminal_history
		(session_id, server_id, seq, ts, command, output, blocked, role) VALUES (?,?,?,?,?,?,?,?)`,
		h.SessionID, h.ServerID, h.Seq, h.Ts, h.Command, nullStr(h.Output), b2i(h.Blocked), nullStr(h.Role))
	return err
}

// ListTerminalHistory returns a session's history with seq greater than sinceSeq.
func (s *Store) ListTerminalHistory(ctx context.Context, sessionID string, sinceSeq int64, limit int) ([]TerminalHistory, error) {
	q := `SELECT id, session_id, server_id, seq, ts, command, COALESCE(output,''), blocked, COALESCE(role,'')
	      FROM terminal_history WHERE session_id=? AND seq > ? ORDER BY seq`
	args := []any{sessionID, sinceSeq}
	if limit > 0 {
		q += " LIMIT ?"
		args = append(args, limit)
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TerminalHistory{}
	for rows.Next() {
		var h TerminalHistory
		var blocked int
		if err := rows.Scan(&h.ID, &h.SessionID, &h.ServerID, &h.Seq, &h.Ts, &h.Command, &h.Output, &blocked, &h.Role); err != nil {
			return nil, err
		}
		h.Blocked = blocked != 0
		out = append(out, h)
	}
	return out, rows.Err()
}
