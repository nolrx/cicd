package store

import (
	"context"
	"database/sql"
)

const repoCols = `id, name, url, fixture_path, default_branch, project_type,
	COALESCE(build_command,''), COALESCE(current_version,''), COALESCE(current_history_id,''),
	scan_status, webhook_secret, created_at, updated_at`

func scanRepo(sc interface{ Scan(...any) error }) (*Repo, error) {
	var r Repo
	err := sc.Scan(&r.ID, &r.Name, &r.URL, &r.FixturePath, &r.DefaultBranch, &r.ProjectType,
		&r.BuildCommand, &r.CurrentVersion, &r.CurrentHistoryID, &r.ScanStatus, &r.WebhookSecret,
		&r.CreatedAt, &r.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// SetRepoWebhookSecret stores (or clears) the repo's webhook HMAC secret.
func (s *Store) SetRepoWebhookSecret(ctx context.Context, id, secret string) error {
	res, err := s.DB.ExecContext(ctx, `UPDATE repos SET webhook_secret=?, updated_at=? WHERE id=?`,
		secret, NowMillis(), id)
	if err != nil {
		return err
	}
	if n, _ := res.RowsAffected(); n == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateRepo inserts a repo.
func (s *Store) CreateRepo(ctx context.Context, r *Repo) error {
	if r.ID == "" {
		r.ID = NewID("repo")
	}
	now := NowMillis()
	if r.CreatedAt == 0 {
		r.CreatedAt = now
	}
	r.UpdatedAt = now
	if r.DefaultBranch == "" {
		r.DefaultBranch = "main"
	}
	if r.ProjectType == "" {
		r.ProjectType = "unknown"
	}
	if r.ScanStatus == "" {
		r.ScanStatus = "idle"
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO repos
		(id, name, url, fixture_path, default_branch, project_type, build_command, current_version, current_history_id, scan_status, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.Name, r.URL, r.FixturePath, r.DefaultBranch, r.ProjectType, nullStr(r.BuildCommand),
		nullStr(r.CurrentVersion), nullStr(r.CurrentHistoryID), r.ScanStatus, r.CreatedAt, r.UpdatedAt)
	return err
}

// GetRepo returns one repo or ErrNotFound.
func (s *Store) GetRepo(ctx context.Context, id string) (*Repo, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+repoCols+` FROM repos WHERE id=?`, id)
	r, err := scanRepo(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return r, err
}

// ListRepos returns all repos ordered by name.
func (s *Store) ListRepos(ctx context.Context) ([]Repo, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+repoCols+` FROM repos ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Repo{}
	for rows.Next() {
		r, err := scanRepo(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}

// DeleteRepo removes a repo.
func (s *Store) DeleteRepo(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM repos WHERE id=?`, id)
	if err != nil {
		return err
	}
	return requireRows(res)
}

// SetRepoScanStatus updates only the scan_status column.
func (s *Store) SetRepoScanStatus(ctx context.Context, id, status string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE repos SET scan_status=?, updated_at=? WHERE id=?`,
		status, NowMillis(), id)
	return err
}

// ApplyScanToRepo records detected project metadata after a successful scan.
func (s *Store) ApplyScanToRepo(ctx context.Context, id, projectType, branch, buildCmd string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE repos SET project_type=?, default_branch=?, build_command=?, scan_status='success', updated_at=? WHERE id=?`,
		projectType, branch, nullStr(buildCmd), NowMillis(), id)
	return err
}

// SetRepoCurrentVersion points the repo at a release version/history row.
func (s *Store) SetRepoCurrentVersion(ctx context.Context, id, version, historyID string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE repos SET current_version=?, current_history_id=?, updated_at=? WHERE id=?`,
		nullStr(version), nullStr(historyID), NowMillis(), id)
	return err
}

// ---- scan results --------------------------------------------------------

const scanCols = `id, repo_id, COALESCE(job_id,''), status, project_type, COALESCE(branch,''),
	COALESCE(commit_sha,''), COALESCE(commit_msg,''), COALESCE(build_command,''), detected,
	COALESCE(error_reason,''), started_at, COALESCE(finished_at,0), created_at`

func scanScanResult(sc interface{ Scan(...any) error }) (*ScanResult, error) {
	var r ScanResult
	err := sc.Scan(&r.ID, &r.RepoID, &r.JobID, &r.Status, &r.ProjectType, &r.Branch,
		&r.CommitSHA, &r.CommitMsg, &r.BuildCommand, &r.Detected, &r.ErrorReason,
		&r.StartedAt, &r.FinishedAt, &r.CreatedAt)
	if err != nil {
		return nil, err
	}
	return &r, nil
}

// InsertScanResult stores the terminal outcome of a scan.
func (s *Store) InsertScanResult(ctx context.Context, r *ScanResult) error {
	if r.ID == "" {
		r.ID = NewID("scan")
	}
	now := NowMillis()
	if r.CreatedAt == 0 {
		r.CreatedAt = now
	}
	if r.Detected == nil {
		r.Detected = JSONMap{}
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO scan_results
		(id, repo_id, job_id, status, project_type, branch, commit_sha, commit_msg, build_command, detected, error_reason, started_at, finished_at, created_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		r.ID, r.RepoID, nullStr(r.JobID), r.Status, r.ProjectType, nullStr(r.Branch), nullStr(r.CommitSHA),
		nullStr(r.CommitMsg), nullStr(r.BuildCommand), r.Detected, nullStr(r.ErrorReason),
		r.StartedAt, nullMillis(r.FinishedAt), r.CreatedAt)
	return err
}

// LatestScanResult returns the most recent scan for a repo, or ErrNotFound.
func (s *Store) LatestScanResult(ctx context.Context, repoID string) (*ScanResult, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+scanCols+` FROM scan_results WHERE repo_id=? ORDER BY created_at DESC LIMIT 1`, repoID)
	r, err := scanScanResult(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return r, err
}

// ListScanResults returns scan history for a repo (most recent first).
func (s *Store) ListScanResults(ctx context.Context, repoID string) ([]ScanResult, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+scanCols+` FROM scan_results WHERE repo_id=? ORDER BY created_at DESC`, repoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ScanResult{}
	for rows.Next() {
		r, err := scanScanResult(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *r)
	}
	return out, rows.Err()
}
