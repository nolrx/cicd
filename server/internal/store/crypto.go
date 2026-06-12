package store

import (
	"context"
	"fmt"

	"igame.github.com/cicd/server/internal/secret"
)

// Encryption-at-rest integration: when a cipher is attached (SetCipher), SSH
// private keys and config-version contents are encrypted before INSERT and
// decrypted right after scan, so every caller above the store keeps seeing
// plaintext. Without a cipher the store reads/writes plaintext exactly as
// before (tests, and dev setups that predate the master key).

// SetCipher attaches the at-rest cipher used for ssh_keys.private_key and
// config_versions.content.
func (s *Store) SetCipher(c *secret.Cipher) { s.cipher = c }

// encrypt seals v when a cipher is configured; plaintext passthrough otherwise.
func (s *Store) encrypt(v string) (string, error) {
	if s.cipher == nil || v == "" {
		return v, nil
	}
	return s.cipher.Encrypt(v)
}

// decrypt opens v ("v1:" rows) and passes plaintext rows through. Encrypted
// rows without a cipher fail loudly rather than leaking ciphertext upward.
func (s *Store) decrypt(v string) (string, error) {
	if !secret.IsEncrypted(v) {
		return v, nil
	}
	if s.cipher == nil {
		return "", fmt.Errorf("数据已加密但未配置 CICD_MASTER_KEY")
	}
	return s.cipher.Decrypt(v)
}

// EncryptExistingSecrets encrypts every not-yet-encrypted ssh private key and
// config-version content in place. Idempotent: rows already carrying the
// ciphertext prefix are skipped. Called once at boot after SetCipher.
func (s *Store) EncryptExistingSecrets(ctx context.Context) (int, error) {
	if s.cipher == nil {
		return 0, nil
	}
	total := 0

	type row struct{ id, val string }
	migrate := func(selectQ, updateQ string) error {
		rows, err := s.DB.QueryContext(ctx, selectQ)
		if err != nil {
			return err
		}
		var pending []row
		for rows.Next() {
			var r row
			if err := rows.Scan(&r.id, &r.val); err != nil {
				rows.Close()
				return err
			}
			if r.val != "" && !secret.IsEncrypted(r.val) {
				pending = append(pending, r)
			}
		}
		rows.Close()
		if err := rows.Err(); err != nil {
			return err
		}
		for _, r := range pending {
			enc, err := s.cipher.Encrypt(r.val)
			if err != nil {
				return err
			}
			if _, err := s.DB.ExecContext(ctx, updateQ, enc, r.id); err != nil {
				return err
			}
			total++
		}
		return nil
	}

	if err := migrate(`SELECT id, private_key FROM ssh_keys`,
		`UPDATE ssh_keys SET private_key=? WHERE id=?`); err != nil {
		return total, fmt.Errorf("加密存量 SSH 私钥失败: %w", err)
	}
	if err := migrate(`SELECT id, content FROM config_versions`,
		`UPDATE config_versions SET content=? WHERE id=?`); err != nil {
		return total, fmt.Errorf("加密存量配置内容失败: %w", err)
	}
	return total, nil
}
