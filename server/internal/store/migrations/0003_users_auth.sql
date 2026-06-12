-- 0003_users_auth.sql — real authentication: local users, token-backed sessions,
-- and per-user audit attribution. Pre-existing sessions (token_hash='') can never
-- match a real token hash, so they are implicitly invalidated.

CREATE TABLE users (
  id            TEXT PRIMARY KEY,
  username      TEXT NOT NULL UNIQUE,
  password_hash TEXT NOT NULL,
  role          TEXT NOT NULL DEFAULT 'viewer'
                  CHECK (role IN ('admin','operator','viewer')),
  is_active     INTEGER NOT NULL DEFAULT 1,
  last_login_at INTEGER,
  created_at    INTEGER NOT NULL,
  updated_at    INTEGER NOT NULL
);

ALTER TABLE sessions ADD COLUMN user_id    TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN token_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN csrf_token TEXT NOT NULL DEFAULT '';
ALTER TABLE sessions ADD COLUMN expires_at INTEGER NOT NULL DEFAULT 0;
CREATE INDEX idx_sessions_token ON sessions(token_hash);
CREATE INDEX idx_sessions_user  ON sessions(user_id);

ALTER TABLE audit_log ADD COLUMN actor_user TEXT;
