package store

import (
	"context"
	"database/sql"
)

const historyCols = `id, repo_id, COALESCE(server_id,''), COALESCE(job_id,''), version,
	COALESCE(commit_sha,''), status, is_current, COALESCE(note,''), created_at`

func scanHistory(sc interface{ Scan(...any) error }) (*ReleaseHistory, error) {
	var h ReleaseHistory
	var cur int
	err := sc.Scan(&h.ID, &h.RepoID, &h.ServerID, &h.JobID, &h.Version, &h.CommitSHA,
		&h.Status, &cur, &h.Note, &h.CreatedAt)
	if err != nil {
		return nil, err
	}
	h.IsCurrent = cur != 0
	return &h, nil
}

// RecordHistory atomically inserts a successful release-history row, marks it the
// current one for the repo, clears the previous current flag, and updates the
// repo's current_version/current_history_id. Returns the new history id.
//
// repos.current_version/current_history_id are the single source of truth;
// is_current is a derived convenience flag for list highlighting only.
func (s *Store) RecordHistory(ctx context.Context, h *ReleaseHistory) (string, error) {
	if h.ID == "" {
		h.ID = NewID("rh")
	}
	if h.CreatedAt == 0 {
		h.CreatedAt = NowMillis()
	}
	if h.Status == "" {
		h.Status = "success"
	}
	err := s.withTx(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx, `UPDATE release_history SET is_current=0 WHERE repo_id=?`, h.RepoID); err != nil {
			return err
		}
		if _, err := tx.ExecContext(ctx, `INSERT INTO release_history
			(id, repo_id, server_id, job_id, version, commit_sha, status, is_current, note, created_at)
			VALUES (?,?,?,?,?,?,?,1,?,?)`,
			h.ID, h.RepoID, nullStr(h.ServerID), nullStr(h.JobID), h.Version, nullStr(h.CommitSHA),
			h.Status, nullStr(h.Note), h.CreatedAt); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE repos SET current_version=?, current_history_id=?, updated_at=? WHERE id=?`,
			h.Version, h.ID, NowMillis(), h.RepoID)
		return err
	})
	if err != nil {
		return "", err
	}
	return h.ID, nil
}

// GetHistory returns one history row or ErrNotFound.
func (s *Store) GetHistory(ctx context.Context, id string) (*ReleaseHistory, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+historyCols+` FROM release_history WHERE id=?`, id)
	h, err := scanHistory(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return h, err
}

// ListHistory returns release history for a repo, most recent first.
func (s *Store) ListHistory(ctx context.Context, repoID string) ([]ReleaseHistory, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+historyCols+` FROM release_history WHERE repo_id=? ORDER BY created_at DESC`, repoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReleaseHistory{}
	for rows.Next() {
		h, err := scanHistory(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *h)
	}
	return out, rows.Err()
}

// ---- auto-update policies ------------------------------------------------

const policyCols = `id, repo_id, COALESCE(server_id,''), is_enabled, requires_approval, branch,
	COALESCE(last_commit_sha,''), created_at, updated_at`

func scanPolicy(sc interface{ Scan(...any) error }) (*AutoUpdatePolicy, error) {
	var p AutoUpdatePolicy
	var enabled, reqApproval int
	err := sc.Scan(&p.ID, &p.RepoID, &p.ServerID, &enabled, &reqApproval, &p.Branch,
		&p.LastCommitSHA, &p.CreatedAt, &p.UpdatedAt)
	if err != nil {
		return nil, err
	}
	p.IsEnabled = enabled != 0
	p.RequiresApproval = reqApproval != 0
	return &p, nil
}

// GetPolicy returns the auto-update policy for a repo, or ErrNotFound.
func (s *Store) GetPolicy(ctx context.Context, repoID string) (*AutoUpdatePolicy, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+policyCols+` FROM auto_update_policies WHERE repo_id=?`, repoID)
	p, err := scanPolicy(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return p, err
}

// UpsertPolicy creates or updates the auto-update policy for a repo.
func (s *Store) UpsertPolicy(ctx context.Context, p *AutoUpdatePolicy) error {
	now := NowMillis()
	existing, err := s.GetPolicy(ctx, p.RepoID)
	if err != nil && err != ErrNotFound {
		return err
	}
	if existing == nil {
		if p.ID == "" {
			p.ID = NewID("aup")
		}
		p.CreatedAt = now
		p.UpdatedAt = now
		if p.Branch == "" {
			p.Branch = "main"
		}
		_, err := s.DB.ExecContext(ctx, `INSERT INTO auto_update_policies
			(id, repo_id, server_id, is_enabled, requires_approval, branch, last_commit_sha, created_at, updated_at)
			VALUES (?,?,?,?,?,?,?,?,?)`,
			p.ID, p.RepoID, nullStr(p.ServerID), b2i(p.IsEnabled), b2i(p.RequiresApproval), p.Branch,
			nullStr(p.LastCommitSHA), p.CreatedAt, p.UpdatedAt)
		return err
	}
	p.ID = existing.ID
	p.UpdatedAt = now
	if p.Branch == "" {
		p.Branch = existing.Branch
	}
	_, err = s.DB.ExecContext(ctx, `UPDATE auto_update_policies SET
		server_id=?, is_enabled=?, requires_approval=?, branch=?, updated_at=? WHERE repo_id=?`,
		nullStr(p.ServerID), b2i(p.IsEnabled), b2i(p.RequiresApproval), p.Branch, p.UpdatedAt, p.RepoID)
	return err
}

// SetPolicyLastCommit records the last simulated commit sha.
func (s *Store) SetPolicyLastCommit(ctx context.Context, repoID, sha string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE auto_update_policies SET last_commit_sha=?, updated_at=? WHERE repo_id=?`,
		sha, NowMillis(), repoID)
	return err
}

// EnabledPolicies returns every auto-update policy with is_enabled set (the
// scheduler's poll set).
func (s *Store) EnabledPolicies(ctx context.Context) ([]AutoUpdatePolicy, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+policyCols+` FROM auto_update_policies WHERE is_enabled=1`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AutoUpdatePolicy{}
	for rows.Next() {
		p, err := scanPolicy(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *p)
	}
	return out, rows.Err()
}
