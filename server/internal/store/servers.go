package store

import (
	"context"
	"database/sql"
)

const serverCols = `id, name, host, port, environment, tags, status,
	COALESCE(last_error,''), driver, username, host_key, mock_outcome, mock_latency_ms, COALESCE(ssh_key_id,''),
	COALESCE(last_checked_at,0), created_at, updated_at`

func scanServer(sc interface{ Scan(...any) error }) (*Server, error) {
	var s Server
	err := sc.Scan(&s.ID, &s.Name, &s.Host, &s.Port, &s.Environment, &s.Tags, &s.Status,
		&s.LastError, &s.Driver, &s.Username, &s.HostKey, &s.MockOutcome, &s.MockLatencyMs, &s.SSHKeyID,
		&s.LastCheckedAt, &s.CreatedAt, &s.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &s, nil
}

// CreateServer inserts a server, assigning ID/timestamps when absent.
func (s *Store) CreateServer(ctx context.Context, sv *Server) error {
	if sv.ID == "" {
		sv.ID = NewID("srv")
	}
	now := NowMillis()
	if sv.CreatedAt == 0 {
		sv.CreatedAt = now
	}
	sv.UpdatedAt = now
	if sv.Status == "" {
		sv.Status = "unknown"
	}
	if sv.MockOutcome == "" {
		sv.MockOutcome = "success"
	}
	if sv.Port == 0 {
		sv.Port = 22
	}
	if sv.Tags == nil {
		sv.Tags = StringSlice{}
	}
	if sv.Driver == "" {
		sv.Driver = "mock"
	}
	if sv.Username == "" {
		sv.Username = "deploy"
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO servers
		(id, name, host, port, environment, tags, status, last_error, driver, username, host_key, mock_outcome, mock_latency_ms, ssh_key_id, last_checked_at, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?,?)`,
		sv.ID, sv.Name, sv.Host, sv.Port, sv.Environment, sv.Tags, sv.Status, nullStr(sv.LastError),
		sv.Driver, sv.Username, sv.HostKey,
		sv.MockOutcome, sv.MockLatencyMs, nullStr(sv.SSHKeyID), nullMillis(sv.LastCheckedAt), sv.CreatedAt, sv.UpdatedAt)
	return err
}

// GetServer returns a single server or ErrNotFound.
func (s *Store) GetServer(ctx context.Context, id string) (*Server, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+serverCols+` FROM servers WHERE id = ?`, id)
	sv, err := scanServer(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return sv, err
}

// ListServers returns all servers ordered by environment then name.
func (s *Store) ListServers(ctx context.Context) ([]Server, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+serverCols+` FROM servers ORDER BY environment, name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Server{}
	for rows.Next() {
		sv, err := scanServer(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *sv)
	}
	return out, rows.Err()
}

// UpdateServer updates the mutable fields of a server.
func (s *Store) UpdateServer(ctx context.Context, sv *Server) error {
	sv.UpdatedAt = NowMillis()
	if sv.Tags == nil {
		sv.Tags = StringSlice{}
	}
	if sv.Driver == "" {
		sv.Driver = "mock"
	}
	if sv.Username == "" {
		sv.Username = "deploy"
	}
	res, err := s.DB.ExecContext(ctx, `UPDATE servers SET
		name=?, host=?, port=?, environment=?, tags=?, driver=?, username=?, mock_outcome=?, mock_latency_ms=?, ssh_key_id=?, updated_at=?
		WHERE id=?`,
		sv.Name, sv.Host, sv.Port, sv.Environment, sv.Tags, sv.Driver, sv.Username,
		sv.MockOutcome, sv.MockLatencyMs, nullStr(sv.SSHKeyID), sv.UpdatedAt, sv.ID)
	if err != nil {
		return err
	}
	return requireRows(res)
}

// SetServerHostKey pins (or resets) the TOFU host key for a server.
func (s *Store) SetServerHostKey(ctx context.Context, id, hostKey string) error {
	_, err := s.DB.ExecContext(ctx, `UPDATE servers SET host_key=?, updated_at=? WHERE id=?`,
		hostKey, NowMillis(), id)
	return err
}

// SetServerStatus records the outcome of a connection test.
func (s *Store) SetServerStatus(ctx context.Context, id, status, lastErr string) error {
	now := NowMillis()
	_, err := s.DB.ExecContext(ctx, `UPDATE servers SET status=?, last_error=?, last_checked_at=?, updated_at=? WHERE id=?`,
		status, nullStr(lastErr), now, now, id)
	return err
}

// DeleteServer removes a server (cascading dirs/configs/etc.).
func (s *Store) DeleteServer(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM servers WHERE id=?`, id)
	if err != nil {
		return err
	}
	return requireRows(res)
}

// ---- resource dirs -------------------------------------------------------

const dirCols = `id, server_id, rel_path, purpose, status, COALESCE(last_error,''),
	COALESCE(checked_at,0), created_at, updated_at`

func scanDir(sc interface{ Scan(...any) error }) (*ResourceDir, error) {
	var d ResourceDir
	err := sc.Scan(&d.ID, &d.ServerID, &d.RelPath, &d.Purpose, &d.Status, &d.LastError,
		&d.CheckedAt, &d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		return nil, err
	}
	return &d, nil
}

// ListResourceDirs returns the resource directories for a server.
func (s *Store) ListResourceDirs(ctx context.Context, serverID string) ([]ResourceDir, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+dirCols+` FROM resource_dirs WHERE server_id=? ORDER BY rel_path`, serverID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ResourceDir{}
	for rows.Next() {
		d, err := scanDir(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *d)
	}
	return out, rows.Err()
}

// GetResourceDir returns one dir or ErrNotFound.
func (s *Store) GetResourceDir(ctx context.Context, id string) (*ResourceDir, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+dirCols+` FROM resource_dirs WHERE id=?`, id)
	d, err := scanDir(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return d, err
}

// CreateResourceDir inserts a resource-dir record (status starts unknown/missing).
func (s *Store) CreateResourceDir(ctx context.Context, d *ResourceDir) error {
	if d.ID == "" {
		d.ID = NewID("dir")
	}
	now := NowMillis()
	if d.CreatedAt == 0 {
		d.CreatedAt = now
	}
	d.UpdatedAt = now
	if d.Purpose == "" {
		d.Purpose = "generic"
	}
	if d.Status == "" {
		d.Status = "unknown"
	}
	_, err := s.DB.ExecContext(ctx, `INSERT INTO resource_dirs
		(id, server_id, rel_path, purpose, status, last_error, checked_at, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?,?,?)`,
		d.ID, d.ServerID, d.RelPath, d.Purpose, d.Status, nullStr(d.LastError),
		nullMillis(d.CheckedAt), d.CreatedAt, d.UpdatedAt)
	return err
}

// SetResourceDirStatus records the result of a filesystem check/create.
func (s *Store) SetResourceDirStatus(ctx context.Context, id, status, lastErr string) error {
	now := NowMillis()
	_, err := s.DB.ExecContext(ctx, `UPDATE resource_dirs SET status=?, last_error=?, checked_at=?, updated_at=? WHERE id=?`,
		status, nullStr(lastErr), now, now, id)
	return err
}
