package store

import (
	"context"
	"database/sql"
)

const sshKeyCols = `id, name, fingerprint, public_key, private_key, created_at, updated_at`

func (s *Store) scanSSHKey(sc interface{ Scan(...any) error }) (*SSHKey, error) {
	var k SSHKey
	err := sc.Scan(&k.ID, &k.Name, &k.Fingerprint, &k.PublicKey, &k.PrivateKey, &k.CreatedAt, &k.UpdatedAt)
	if err != nil {
		return nil, err
	}
	if k.PrivateKey, err = s.decrypt(k.PrivateKey); err != nil {
		return nil, err
	}
	return &k, nil
}

// CreateSSHKey inserts an SSH key, assigning ID/timestamps when absent. The
// private key is encrypted at rest when a cipher is configured; k keeps the
// plaintext so callers can use it immediately.
func (s *Store) CreateSSHKey(ctx context.Context, k *SSHKey) error {
	if k.ID == "" {
		k.ID = NewID("key")
	}
	now := NowMillis()
	if k.CreatedAt == 0 {
		k.CreatedAt = now
	}
	k.UpdatedAt = now
	priv, err := s.encrypt(k.PrivateKey)
	if err != nil {
		return err
	}
	_, err = s.DB.ExecContext(ctx, `INSERT INTO ssh_keys
		(id, name, fingerprint, public_key, private_key, created_at, updated_at)
		VALUES (?,?,?,?,?,?,?)`,
		k.ID, k.Name, k.Fingerprint, k.PublicKey, priv, k.CreatedAt, k.UpdatedAt)
	return err
}

// GetSSHKey returns a single key or ErrNotFound.
func (s *Store) GetSSHKey(ctx context.Context, id string) (*SSHKey, error) {
	row := s.DB.QueryRowContext(ctx, `SELECT `+sshKeyCols+` FROM ssh_keys WHERE id = ?`, id)
	k, err := s.scanSSHKey(row)
	if err == sql.ErrNoRows {
		return nil, ErrNotFound
	}
	return k, err
}

// ListSSHKeys returns all keys ordered by name.
func (s *Store) ListSSHKeys(ctx context.Context) ([]SSHKey, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT `+sshKeyCols+` FROM ssh_keys ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []SSHKey{}
	for rows.Next() {
		k, err := s.scanSSHKey(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, *k)
	}
	return out, rows.Err()
}

// DeleteSSHKey removes a key. Callers must check ServersUsingSSHKey first; the
// check-then-delete is not transactional, which is acceptable for this
// simulated console.
func (s *Store) DeleteSSHKey(ctx context.Context, id string) error {
	res, err := s.DB.ExecContext(ctx, `DELETE FROM ssh_keys WHERE id=?`, id)
	if err != nil {
		return err
	}
	return requireRows(res)
}

// ServersUsingSSHKey returns the names of servers bound to the key, for
// building the delete-blocked error message.
func (s *Store) ServersUsingSSHKey(ctx context.Context, keyID string) ([]string, error) {
	rows, err := s.DB.QueryContext(ctx, `SELECT name FROM servers WHERE ssh_key_id=? ORDER BY name`, keyID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	return out, rows.Err()
}
