package store

import (
	"context"
	"database/sql"
)

const deployCfgCols = `id, repo_id, server_id, deploy_path, restart_command, health_check_url, keep_releases, created_at, updated_at`

func scanDeployCfg(sc interface{ Scan(...any) error }) (*DeployConfig, error) {
	var d DeployConfig
	err := sc.Scan(&d.ID, &d.RepoID, &d.ServerID, &d.DeployPath, &d.RestartCommand,
		&d.HealthCheckURL, &d.KeepReleases, &d.CreatedAt, &d.UpdatedAt)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// GetDeployConfig returns the deploy config for (repo, server), or ErrNotFound.
func (s *Store) GetDeployConfig(ctx context.Context, repoID, serverID string) (*DeployConfig, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+deployCfgCols+` FROM deploy_configs
		WHERE repo_id=? AND server_id=?`, repoID, serverID)
	return scanDeployCfg(row)
}

// ListDeployConfigs returns all deploy configs for a repo.
func (s *Store) ListDeployConfigs(ctx context.Context, repoID string) ([]DeployConfig, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+deployCfgCols+` FROM deploy_configs
		WHERE repo_id=? ORDER BY created_at`, repoID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeployConfig{}
	for rows.Next() {
		d, err := scanDeployCfg(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// UpsertDeployConfig creates or updates the deploy config for (repo, server).
func (s *Store) UpsertDeployConfig(ctx context.Context, d *DeployConfig) error {
	now := NowMillis()
	if d.KeepReleases <= 0 {
		d.KeepReleases = 5
	}
	if d.ID == "" {
		d.ID = NewID("dcfg")
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO deploy_configs
		(id, repo_id, server_id, deploy_path, restart_command, health_check_url, keep_releases, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?)
		ON CONFLICT(repo_id, server_id) DO UPDATE SET
			deploy_path=excluded.deploy_path, restart_command=excluded.restart_command,
			health_check_url=excluded.health_check_url, keep_releases=excluded.keep_releases,
			updated_at=excluded.updated_at`,
		d.ID, d.RepoID, d.ServerID, d.DeployPath, d.RestartCommand, d.HealthCheckURL, d.KeepReleases, now, now)
	if err != nil {
		return err
	}
	got, err := s.GetDeployConfig(ctx, d.RepoID, d.ServerID)
	if err == nil {
		*d = *got
	}
	return nil
}
