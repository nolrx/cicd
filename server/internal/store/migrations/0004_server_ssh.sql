-- 0004_server_ssh.sql — real SSH connectivity: per-server driver selection,
-- login username, and pinned host key (TOFU). driver='mock' preserves the
-- original simulated behavior; driver='ssh' dials the real host.

ALTER TABLE servers ADD COLUMN driver   TEXT NOT NULL DEFAULT 'mock'
  CHECK (driver IN ('mock','ssh'));
ALTER TABLE servers ADD COLUMN username TEXT NOT NULL DEFAULT 'deploy';
ALTER TABLE servers ADD COLUMN host_key TEXT NOT NULL DEFAULT '';
