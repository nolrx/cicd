-- 0002_ssh_keys.sql — user-uploaded SSH keys (simulated) and server binding.

CREATE TABLE ssh_keys (
  id          TEXT PRIMARY KEY,
  name        TEXT NOT NULL UNIQUE,
  fingerprint TEXT NOT NULL,
  public_key  TEXT NOT NULL DEFAULT '',
  private_key TEXT NOT NULL,
  created_at  INTEGER NOT NULL,
  updated_at  INTEGER NOT NULL
);

ALTER TABLE servers ADD COLUMN ssh_key_id TEXT REFERENCES ssh_keys(id);

CREATE INDEX idx_servers_ssh_key ON servers(ssh_key_id);
