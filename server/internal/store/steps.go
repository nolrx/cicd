package store

import (
	"context"
	"database/sql"
)

// InsertSteps creates the ordered pending steps for a job (seq 1..n).
func (s *Store) InsertSteps(ctx context.Context, jobID string, names []string) error {
	return s.withTx(ctx, func(tx *sql.Tx) error {
		for i, name := range names {
			if _, err := tx.ExecContext(ctx,
				`INSERT INTO job_steps (job_id, seq, name, status) VALUES (?,?,?, 'pending')`,
				jobID, i+1, name); err != nil {
				return err
			}
		}
		return nil
	})
}

// ListSteps returns a job's steps in order.
func (s *Store) ListSteps(ctx context.Context, jobID string) ([]JobStep, error) {
	rows, err := s.DB.QueryContext(ctx,
		`SELECT id, job_id, seq, name, status, COALESCE(started_at,0), COALESCE(finished_at,0), COALESCE(error,'')
		 FROM job_steps WHERE job_id=? ORDER BY seq`, jobID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JobStep{}
	for rows.Next() {
		var st JobStep
		if err := rows.Scan(&st.ID, &st.JobID, &st.Seq, &st.Name, &st.Status,
			&st.StartedAt, &st.FinishedAt, &st.Error); err != nil {
			return nil, err
		}
		out = append(out, st)
	}
	return out, rows.Err()
}

// StartStep marks a step running.
func (s *Store) StartStep(ctx context.Context, jobID string, seq int) error {
	_, err := s.DB.ExecContext(ctx,
		`UPDATE job_steps SET status='running', started_at=? WHERE job_id=? AND seq=?`,
		NowMillis(), jobID, seq)
	return err
}

// FinishStep marks a step success/failed/skipped with an optional error.
func (s *Store) FinishStep(ctx context.Context, jobID string, seq int, status, errMsg string) error {
	_, err := s.DB.ExecContext(ctx,
		`UPDATE job_steps SET status=?, finished_at=?, error=? WHERE job_id=? AND seq=?`,
		status, NowMillis(), nullStr(errMsg), jobID, seq)
	return err
}

// SkipRemainingSteps marks every still-pending/running step of a job as skipped
// (used on failure and on restart recovery).
func (s *Store) SkipRemainingSteps(ctx context.Context, jobID string) error {
	_, err := s.DB.ExecContext(ctx,
		`UPDATE job_steps SET status='skipped', finished_at=? WHERE job_id=? AND status IN ('pending','running')`,
		NowMillis(), jobID)
	return err
}

// ---- job logs ------------------------------------------------------------

// MaxJobLogSeq returns the highest log seq for a job (0 if none) so an engine can
// seed its in-memory atomic counter on first emit / after restart.
func (s *Store) MaxJobLogSeq(ctx context.Context, jobID string) (int64, error) {
	var seq sql.NullInt64
	err := s.DB.QueryRowContext(ctx, `SELECT MAX(seq) FROM job_logs WHERE job_id=?`, jobID).Scan(&seq)
	if err != nil {
		return 0, err
	}
	return seq.Int64, nil
}

// AppendJobLog inserts a log line at the given seq.
func (s *Store) AppendJobLog(ctx context.Context, jobID string, seq int64, level, step, message string) (*JobLog, error) {
	now := NowMillis()
	if level == "" {
		level = "info"
	}
	_, err := s.DB.ExecContext(ctx,
		`INSERT INTO job_logs (job_id, seq, ts, level, step, message) VALUES (?,?,?,?,?,?)`,
		jobID, seq, now, level, nullStr(step), message)
	if err != nil {
		return nil, err
	}
	return &JobLog{JobID: jobID, Seq: seq, Ts: now, Level: level, Step: step, Message: message}, nil
}

// ListJobLogs returns a job's logs with seq greater than sinceSeq, in order.
func (s *Store) ListJobLogs(ctx context.Context, jobID string, sinceSeq int64, limit int) ([]JobLog, error) {
	q := `SELECT id, job_id, seq, ts, level, COALESCE(step,''), message
	      FROM job_logs WHERE job_id=? AND seq > ? ORDER BY seq`
	args := []any{jobID, sinceSeq}
	if limit > 0 {
		q += " LIMIT ?"
		args = append(args, limit)
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []JobLog{}
	for rows.Next() {
		var l JobLog
		if err := rows.Scan(&l.ID, &l.JobID, &l.Seq, &l.Ts, &l.Level, &l.Step, &l.Message); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}
