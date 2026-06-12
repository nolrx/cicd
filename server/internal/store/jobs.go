package store

import (
	"context"
	"database/sql"
	"strings"
)

const jobCols = `id, type, COALESCE(repo_id,''), COALESCE(server_id,''), COALESCE(environment,''),
	status, trigger, requires_approval, prod_confirmed, COALESCE(target_version,''),
	COALESCE(rollback_history_id,''), COALESCE(created_by_role,''), COALESCE(error_reason,''),
	created_at, updated_at, COALESCE(started_at,0), COALESCE(finished_at,0)`

func scanJob(sc interface{ Scan(...any) error }) (*Job, error) {
	var j Job
	var reqApproval, prodConfirmed int
	err := sc.Scan(&j.ID, &j.Type, &j.RepoID, &j.ServerID, &j.Environment, &j.Status, &j.Trigger,
		&reqApproval, &prodConfirmed, &j.TargetVersion, &j.RollbackHistoryID, &j.CreatedByRole,
		&j.ErrorReason, &j.CreatedAt, &j.UpdatedAt, &j.StartedAt, &j.FinishedAt)
	if err != nil {
		return nil, err
	}
	j.RequiresApproval = reqApproval != 0
	j.ProdConfirmed = prodConfirmed != 0
	return &j, nil
}

// CreateJob inserts a job row.
func (s *Store) CreateJob(ctx context.Context, j *Job) error {
	if j.ID == "" {
		j.ID = NewID("job")
	}
	now := NowMillis()
	if j.CreatedAt == 0 {
		j.CreatedAt = now
	}
	j.UpdatedAt = now
	if j.Status == "" {
		j.Status = "created"
	}
	if j.Trigger == "" {
		j.Trigger = "manual"
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO jobs
		(id, type, repo_id, server_id, environment, status, trigger, requires_approval, prod_confirmed,
		 target_version, rollback_history_id, created_by_role, error_reason, created_at, updated_at, started_at, finished_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		j.ID, j.Type, nullStr(j.RepoID), nullStr(j.ServerID), nullStr(j.Environment), j.Status, j.Trigger,
		b2i(j.RequiresApproval), b2i(j.ProdConfirmed), nullStr(j.TargetVersion), nullStr(j.RollbackHistoryID),
		nullStr(j.CreatedByRole), nullStr(j.ErrorReason), j.CreatedAt, j.UpdatedAt,
		nullMillis(j.StartedAt), nullMillis(j.FinishedAt))
	return err
}

// GetJob returns one job (without steps) or ErrNotFound.
func (s *Store) GetJob(ctx context.Context, id string) (*Job, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE id=?`, id)
	j, err := scanJob(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return j, err
}

// GetJobWithSteps returns a job with its ordered steps hydrated.
func (s *Store) GetJobWithSteps(ctx context.Context, id string) (*Job, error) {
	j, err := s.GetJob(ctx, id)
	if err != nil {
		return nil, err
	}
	steps, err := s.ListSteps(ctx, id)
	if err != nil {
		return nil, err
	}
	j.Steps = steps
	return j, nil
}

// JobFilter narrows ListJobs.
type JobFilter struct {
	Type     string
	Status   string
	Statuses []string
	RepoID   string
	Limit    int
	Offset   int
}

// ListJobs returns jobs (most recent first) matching the filter.
func (s *Store) ListJobs(ctx context.Context, f JobFilter) ([]Job, error) {
	var where []string
	var args []any
	if f.Type != "" {
		where = append(where, "type=?")
		args = append(args, f.Type)
	}
	if f.Status != "" {
		where = append(where, "status=?")
		args = append(args, f.Status)
	}
	if len(f.Statuses) > 0 {
		ph := strings.TrimSuffix(strings.Repeat("?,", len(f.Statuses)), ",")
		where = append(where, "status IN ("+ph+")")
		for _, st := range f.Statuses {
			args = append(args, st)
		}
	}
	if f.RepoID != "" {
		where = append(where, "repo_id=?")
		args = append(args, f.RepoID)
	}
	q := `SELECT ` + jobCols + ` FROM jobs`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY created_at DESC"
	if f.Limit > 0 {
		q += " LIMIT ?"
		args = append(args, f.Limit)
		if f.Offset > 0 {
			q += " OFFSET ?"
			args = append(args, f.Offset)
		}
	}
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Job{}
	for rows.Next() {
		j, err := scanJob(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *j)
	}
	return out, rows.Err()
}

// UpdateJobStatus sets the status (and updated_at), optionally stamping
// started_at/finished_at based on the new state.
func (s *Store) UpdateJobStatus(ctx context.Context, id, status string) error {
	now := NowMillis()
	var setStarted, setFinished string
	switch status {
	case "running":
		setStarted = ", started_at=COALESCE(started_at,?)"
	case "success", "failed", "rejected", "cancelled":
		setFinished = ", finished_at=?"
	}
	q := `UPDATE jobs SET status=?, updated_at=?` + setStarted + setFinished + ` WHERE id=?`
	args := []any{status, now}
	if setStarted != "" {
		args = append(args, now)
	}
	if setFinished != "" {
		args = append(args, now)
	}
	args = append(args, id)
	_, err := s.DB.ExecContext(ctx, q, args...)
	return err
}

// SetJobError marks a job failed with a reason.
func (s *Store) SetJobError(ctx context.Context, id, reason string) error {
	now := NowMillis()
	_, err := s.DB.ExecContext(ctx, `UPDATE jobs SET status='failed', error_reason=?, finished_at=?, updated_at=? WHERE id=?`,
		reason, now, now, id)
	return err
}

// SetJobConfirmed flips prod_confirmed on.
func (s *Store) SetJobConfirmed(ctx context.Context, id string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE jobs SET prod_confirmed=1, updated_at=? WHERE id=?`, NowMillis(), id)
	return err
}

// ClaimNextQueuedJob atomically transitions the oldest queued job to running and
// returns it, or (nil, nil) if none are queued.
func (s *Store) ClaimNextQueuedJob(ctx context.Context) (*Job, error) {
	var claimed *Job
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		var id string
		err := tx.QueryRowContext(ctx, `SELECT id FROM jobs WHERE status='queued' ORDER BY created_at LIMIT 1`).Scan(&id)
		if err == sql.ErrNoRows {
			return nil
		}
		if err != nil {
			return err
		}
		now := NowMillis()
		res, err := tx.ExecContext(ctx, `UPDATE jobs SET status='running', started_at=COALESCE(started_at,?), updated_at=? WHERE id=? AND status='queued'`,
			now, now, id)
		if err != nil {
			return err
		}
		if n, _ := res.RowsAffected(); n == 0 {
			return nil // lost the race
		}
		row := tx.QueryRowContext(ctx, `SELECT `+jobCols+` FROM jobs WHERE id=?`, id)
		claimed, err = scanJob(row)
		return err
	})
	return claimed, err
}

// JobsByStatus returns jobs in the given statuses (used by restart recovery).
func (s *Store) JobsByStatus(ctx context.Context, statuses ...string) ([]Job, error) {
	return s.ListJobs(ctx, JobFilter{Statuses: statuses})
}
