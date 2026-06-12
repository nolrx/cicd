package store

import (
	"context"
	"database/sql"
)

const cfgFileCols = `cf.id, cf.server_id, cf.rel_path, cf.format, COALESCE(cf.current_version_id,''),
	cf.created_at, cf.updated_at, COALESCE(cv.version_no, 0)`

func scanConfigFile(sc interface{ Scan(...any) error }) (*ConfigFile, error) {
	var c ConfigFile
	err := sc.Scan(&c.ID, &c.ServerID, &c.RelPath, &c.Format, &c.CurrentVersionID,
		&c.CreatedAt, &c.UpdatedAt, &c.VersionNo)
	if err != nil {
		return nil, err
	}
	return &c, nil
}

const cfgFileFrom = ` FROM config_files cf LEFT JOIN config_versions cv ON cv.id = cf.current_version_id`

// UpsertConfigFile inserts or returns the config-file row for (server, relPath).
func (s *Store) UpsertConfigFile(ctx context.Context, serverID, relPath, format string) (*ConfigFile, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+cfgFileCols+cfgFileFrom+` WHERE cf.server_id=? AND cf.rel_path=?`, serverID, relPath)
	cf, err := scanConfigFile(row)
	if err == nil {
		return cf, nil
	}
	if err != sql.ErrNoRows {
		return nil, err
	}
	id := NewID("cfg")
	now := NowMillis()
	if _, err := s.DB.ExecContext(ctx, `INSERT INTO config_files
		(id, server_id, rel_path, format, created_at, updated_at) VALUES (?,?,?,?,?,?)`,
		id, serverID, relPath, format, now, now); err != nil {
		return nil, err
	}
	return s.GetConfigFile(ctx, id)
}

// GetConfigFile returns one config-file row or ErrNotFound.
func (s *Store) GetConfigFile(ctx context.Context, id string) (*ConfigFile, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+cfgFileCols+cfgFileFrom+` WHERE cf.id=?`, id)
	cf, err := scanConfigFile(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return cf, err
}

// ListConfigFiles returns config files, optionally filtered by server.
func (s *Store) ListConfigFiles(ctx context.Context, serverID string) ([]ConfigFile, error) {
	q := `SELECT ` + cfgFileCols + cfgFileFrom
	var args []any
	if serverID != "" {
		q += ` WHERE cf.server_id=?`
		args = append(args, serverID)
	}
	q += ` ORDER BY cf.server_id, cf.rel_path`
	rows, err := s.DB.QueryContext(ctx, q, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ConfigFile{}
	for rows.Next() {
		cf, err := scanConfigFile(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *cf)
	}
	return out, rows.Err()
}

const cfgVerCols = `id, config_file_id, version_no, content, secret_paths,
	COALESCE(author_role,''), COALESCE(comment,''), created_at`

func (s *Store) scanConfigVersion(sc interface{ Scan(...any) error }) (*ConfigVersion, error) {
	var v ConfigVersion
	err := sc.Scan(&v.ID, &v.ConfigFileID, &v.VersionNo, &v.Content, &v.SecretPaths,
		&v.AuthorRole, &v.Comment, &v.CreatedAt)
	if err != nil {
		return nil, err
	}
	// content is encrypted whole at rest; masking always runs on the decrypted
	// plaintext at the API layer, so Detect/Mask/Restore stay unchanged.
	if v.Content, err = s.decrypt(v.Content); err != nil {
		return nil, err
	}
	return &v, nil
}

// CreateConfigVersion writes a new version (version_no = max+1) and atomically
// repoints the file's current_version_id at it. Returns the new version.
func (s *Store) CreateConfigVersion(ctx context.Context, v *ConfigVersion) (*ConfigVersion, error) {
	if v.ID == "" {
		v.ID = NewID("cfgver")
	}
	if v.CreatedAt == 0 {
		v.CreatedAt = NowMillis()
	}
	if v.SecretPaths == nil {
		v.SecretPaths = StringSlice{}
	}
	content, err := s.encrypt(v.Content)
	if err != nil {
		return nil, err
	}
	err = s.withTx(ctx, func(tx *sql.Tx) error {
		var maxNo sql.NullInt64
		if err := tx.QueryRowContext(ctx, `SELECT MAX(version_no) FROM config_versions WHERE config_file_id=?`, v.ConfigFileID).Scan(&maxNo); err != nil {
			return err
		}
		v.VersionNo = int(maxNo.Int64) + 1
		if _, err := tx.ExecContext(ctx, `INSERT INTO config_versions
			(id, config_file_id, version_no, content, secret_paths, author_role, comment, created_at)
			VALUES (?,?,?,?,?,?,?,?)`,
			v.ID, v.ConfigFileID, v.VersionNo, content, v.SecretPaths, nullStr(v.AuthorRole),
			nullStr(v.Comment), v.CreatedAt); err != nil {
			return err
		}
		_, err := tx.ExecContext(ctx, `UPDATE config_files SET current_version_id=?, updated_at=? WHERE id=?`,
			v.ID, NowMillis(), v.ConfigFileID)
		return err
	})
	if err != nil {
		return nil, err
	}
	return v, nil
}

// GetConfigVersion returns one version or ErrNotFound.
func (s *Store) GetConfigVersion(ctx context.Context, id string) (*ConfigVersion, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+cfgVerCols+` FROM config_versions WHERE id=?`, id)
	v, err := s.scanConfigVersion(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return v, err
}

// GetCurrentConfigVersion returns the file's current version, or ErrNotFound.
func (s *Store) GetCurrentConfigVersion(ctx context.Context, fileID string) (*ConfigVersion, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+cfgVerCols+`
		FROM config_versions WHERE config_file_id=? ORDER BY version_no DESC LIMIT 1`, fileID)
	v, err := s.scanConfigVersion(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return v, err
}

// ListConfigVersions returns all versions of a file, newest first.
func (s *Store) ListConfigVersions(ctx context.Context, fileID string) ([]ConfigVersion, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+cfgVerCols+` FROM config_versions WHERE config_file_id=? ORDER BY version_no DESC`, fileID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ConfigVersion{}
	for rows.Next() {
		v, err := s.scanConfigVersion(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *v)
	}
	return out, rows.Err()
}
