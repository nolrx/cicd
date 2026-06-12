package store

import (
	"context"
	"strings"
)

// InsertAppLog appends an application log line.
func (s *Store) InsertAppLog(ctx context.Context, level, source, serverID, message string) (*AppLog, error) {
	if level == "" {
		level = "info"
	}
	now := NowMillis()
	res, err := s.DB.ExecContext(ctx, `INSERT INTO app_logs (ts, level, source, server_id, message) VALUES (?,?,?,?,?)`,
		now, level, nullStr(source), nullStr(serverID), message)
	if err != nil {
		return nil, err
	}
	id, _ := res.LastInsertId()
	return &AppLog{ID: id, Ts: now, Level: level, Source: source, ServerID: serverID, Message: message}, nil
}

// LogFilter narrows app/deploy log queries.
type LogFilter struct {
	Level   string
	Search  string
	RepoID  string
	SinceID int64
	Limit   int
	Offset  int
}

// ListAppLogs returns application logs (DESC by default, ASC when tailing via SinceID).
func (s *Store) ListAppLogs(ctx context.Context, f LogFilter) ([]AppLog, error) {
	var where []string
	var args []any
	if f.Level != "" {
		where = append(where, "level=?")
		args = append(args, f.Level)
	}
	if f.Search != "" {
		where = append(where, "(message LIKE ? OR source LIKE ?)")
		like := "%" + f.Search + "%"
		args = append(args, like, like)
	}
	order := "DESC"
	if f.SinceID > 0 {
		where = append(where, "id > ?")
		args = append(args, f.SinceID)
		order = "ASC"
	}
	q := `SELECT id, ts, level, COALESCE(source,''), COALESCE(server_id,''), message FROM app_logs`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY id " + order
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
	out := []AppLog{}
	for rows.Next() {
		var l AppLog
		if err := rows.Scan(&l.ID, &l.Ts, &l.Level, &l.Source, &l.ServerID, &l.Message); err != nil {
			return nil, err
		}
		out = append(out, l)
	}
	return out, rows.Err()
}

// DeployLog is a job_logs row enriched with its job's repo/type for the deploy tab.
type DeployLog struct {
	JobLog
	RepoID  string `json:"repoId"`
	JobType string `json:"jobType"`
}

// ListDeployLogs returns deployment (job) logs across jobs.
func (s *Store) ListDeployLogs(ctx context.Context, f LogFilter) ([]DeployLog, error) {
	var where []string
	var args []any
	if f.Search != "" {
		where = append(where, "(jl.message LIKE ? OR jl.step LIKE ?)")
		like := "%" + f.Search + "%"
		args = append(args, like, like)
	}
	if f.RepoID != "" {
		where = append(where, "j.repo_id=?")
		args = append(args, f.RepoID)
	}
	if f.Level != "" {
		where = append(where, "jl.level=?")
		args = append(args, f.Level)
	}
	order := "DESC"
	if f.SinceID > 0 {
		where = append(where, "jl.id > ?")
		args = append(args, f.SinceID)
		order = "ASC"
	}
	q := `SELECT jl.id, jl.job_id, jl.seq, jl.ts, jl.level, COALESCE(jl.step,''), jl.message,
		COALESCE(j.repo_id,''), j.type
		FROM job_logs jl JOIN jobs j ON j.id = jl.job_id`
	if len(where) > 0 {
		q += " WHERE " + strings.Join(where, " AND ")
	}
	q += " ORDER BY jl.id " + order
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
	out := []DeployLog{}
	for rows.Next() {
		var d DeployLog
		if err := rows.Scan(&d.ID, &d.JobID, &d.Seq, &d.Ts, &d.Level, &d.Step, &d.Message, &d.RepoID, &d.JobType); err != nil {
			return nil, err
		}
		out = append(out, d)
	}
	return out, rows.Err()
}

// MaxLogIDs returns the current maximum ids of app_logs, job_logs and audit_log
// (0 when empty), used to initialize live-tail cursors.
func (s *Store) MaxLogIDs(ctx context.Context) (appID, deployID, auditID int64, err error) {
	row := s.DB.QueryRowContext(ctx, `SELECT
		(SELECT COALESCE(MAX(id),0) FROM app_logs),
		(SELECT COALESCE(MAX(id),0) FROM job_logs),
		(SELECT COALESCE(MAX(id),0) FROM audit_log)`)
	err = row.Scan(&appID, &deployID, &auditID)
	return
}

// ---- dashboard -----------------------------------------------------------

// DashboardSummary aggregates counts for the dashboard landing page.
type DashboardSummary struct {
	Servers struct {
		Online  int `json:"online"`
		Offline int `json:"offline"`
		Error   int `json:"error"`
		Unknown int `json:"unknown"`
		Total   int `json:"total"`
	} `json:"servers"`
	Jobs struct {
		Running         int `json:"running"`
		Queued          int `json:"queued"`
		PendingApproval int `json:"pendingApproval"`
	} `json:"jobs"`
	Repos            int   `json:"repos"`
	RecentJobs       []Job `json:"recentJobs"`
	PendingApprovals []Job `json:"pendingApprovals"`
}

// DashboardSummary computes the dashboard aggregates.
func (s *Store) DashboardSummary(ctx context.Context) (*DashboardSummary, error) {
	var d DashboardSummary

	rows, err := s.DB.QueryContext(ctx, `SELECT status, COUNT(1) FROM servers GROUP BY status`)
	if err != nil {
		return nil, err
	}
	for rows.Next() {
		var st string
		var n int
		if err := rows.Scan(&st, &n); err != nil {
			rows.Close()
			return nil, err
		}
		switch st {
		case "online":
			d.Servers.Online = n
		case "offline":
			d.Servers.Offline = n
		case "error":
			d.Servers.Error = n
		default:
			d.Servers.Unknown += n
		}
		d.Servers.Total += n
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		return nil, err
	}

	jrows, err := s.DB.QueryContext(ctx, `SELECT status, COUNT(1) FROM jobs GROUP BY status`)
	if err != nil {
		return nil, err
	}
	for jrows.Next() {
		var st string
		var n int
		if err := jrows.Scan(&st, &n); err != nil {
			jrows.Close()
			return nil, err
		}
		switch st {
		case "running":
			d.Jobs.Running = n
		case "queued":
			d.Jobs.Queued = n
		case "pending_approval":
			d.Jobs.PendingApproval = n
		}
	}
	jrows.Close()
	if err := jrows.Err(); err != nil {
		return nil, err
	}

	if err := s.DB.QueryRowContext(ctx, `SELECT COUNT(1) FROM repos`).Scan(&d.Repos); err != nil {
		return nil, err
	}

	recent, err := s.ListJobs(ctx, JobFilter{Limit: 8})
	if err != nil {
		return nil, err
	}
	d.RecentJobs = recent

	pending, err := s.ListJobs(ctx, JobFilter{Status: "pending_approval", Limit: 20})
	if err != nil {
		return nil, err
	}
	d.PendingApprovals = pending
	return &d, nil
}
