package store

import (
	"context"
	"database/sql"
)

// TerminalRecording is one real (ssh PTY) terminal session.
type TerminalRecording struct {
	ID         string `json:"id"`
	ServerID   string `json:"serverId"`
	ActorUser  string `json:"actorUser"`
	ActorRole  string `json:"actorRole"`
	StartedAt  Millis `json:"startedAt"`
	FinishedAt Millis `json:"finishedAt"`
	CreatedAt  Millis `json:"createdAt"`
}

// TerminalRecordingFrame is one chunk of PTY traffic ("in" = keystrokes,
// "out" = screen output), base64-encoded.
type TerminalRecordingFrame struct {
	Seq    int64  `json:"seq"`
	AtMs   int64  `json:"atMs"`
	Stream string `json:"stream"`
	Data   string `json:"data"`
}

// StartTerminalRecording creates a recording row and returns its ID.
func (s *Store) StartTerminalRecording(ctx context.Context, serverID, user, role string) (string, error) {
	id := NewID("trec")
	now := NowMillis()
	_, err := s.DB.ExecContext(ctx, `INSERT INTO terminal_recordings
		(id, server_id, actor_user, actor_role, started_at, created_at) VALUES (?,?,?,?,?,?)`,
		id, serverID, user, role, now, now)
	return id, err
}

// FinishTerminalRecording stamps the session end.
func (s *Store) FinishTerminalRecording(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE terminal_recordings SET finished_at=? WHERE id=?`, NowMillis(), id)
	return err
}

// AppendRecordingFrame stores one PTY chunk.
func (s *Store) AppendRecordingFrame(ctx context.Context, recordingID string, seq, atMs int64, stream, data string) error {
	_, err := s.DB.ExecContext(ctx, `INSERT INTO terminal_recording_frames
		(recording_id, seq, at_ms, stream, data) VALUES (?,?,?,?,?)`,
		recordingID, seq, atMs, stream, data)
	return err
}

// ListTerminalRecordings returns recordings for a server, newest first.
func (s *Store) ListTerminalRecordings(ctx context.Context, serverID string, limit int) ([]TerminalRecording, error) {
	if limit <= 0 {
		limit = 50
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT id, server_id, actor_user, actor_role,
		started_at, COALESCE(finished_at,0), created_at
		FROM terminal_recordings WHERE server_id=? ORDER BY started_at DESC LIMIT ?`, serverID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TerminalRecording{}
	for rows.Next() {
		var r TerminalRecording
		if err := rows.Scan(&r.ID, &r.ServerID, &r.ActorUser, &r.ActorRole,
			&r.StartedAt, &r.FinishedAt, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// GetRecordingFrames returns a recording's frames in order (for replay).
func (s *Store) GetRecordingFrames(ctx context.Context, recordingID string) ([]TerminalRecordingFrame, error) {
	var exists string
	err := s.DB.QueryRowContext(ctx, `SELECT id FROM terminal_recordings WHERE id=?`, recordingID).Scan(&exists)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	rows, err := s.DB.QueryContext(ctx, `SELECT seq, at_ms, stream, data
		FROM terminal_recording_frames WHERE recording_id=? ORDER BY seq`, recordingID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TerminalRecordingFrame{}
	for rows.Next() {
		var f TerminalRecordingFrame
		if err := rows.Scan(&f.Seq, &f.AtMs, &f.Stream, &f.Data); err != nil {
			return nil, err
		}
		out = append(out, f)
	}
	return out, rows.Err()
}
