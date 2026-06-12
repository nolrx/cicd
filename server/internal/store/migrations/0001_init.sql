-- 0001_init.sql — full schema for the CICD console.
-- Conventions: TEXT enums + CHECK; *_at columns are INTEGER unix-milliseconds;
-- top-level entity IDs are prefixed TEXT (ULID-ish); append-only children use
-- INTEGER AUTOINCREMENT rowids + a per-parent `seq` cursor.
-- (schema_migrations is owned/created by the migration runner, not here.)

------------------------------------------------------------------------
-- settings & sessions
------------------------------------------------------------------------
CREATE TABLE app_settings (
  key        TEXT PRIMARY KEY,
  value      TEXT NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE sessions (
  id         TEXT PRIMARY KEY,
  role       TEXT NOT NULL DEFAULT 'viewer'
               CHECK (role IN ('admin','operator','viewer')),
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

------------------------------------------------------------------------
-- servers & resource directories
------------------------------------------------------------------------
CREATE TABLE servers (
  id              TEXT PRIMARY KEY,
  name            TEXT NOT NULL UNIQUE,
  host            TEXT NOT NULL,
  port            INTEGER NOT NULL DEFAULT 22,
  environment     TEXT NOT NULL CHECK (environment IN ('prod','staging','dev')),
  tags            TEXT NOT NULL DEFAULT '[]',
  status          TEXT NOT NULL DEFAULT 'unknown'
                    CHECK (status IN ('unknown','online','offline','error')),
  last_error      TEXT,
  mock_outcome    TEXT NOT NULL DEFAULT 'success'
                    CHECK (mock_outcome IN ('success','timeout','auth_failed','refused')),
  mock_latency_ms INTEGER NOT NULL DEFAULT 400,
  last_checked_at INTEGER,
  created_at      INTEGER NOT NULL,
  updated_at      INTEGER NOT NULL
);
CREATE INDEX idx_servers_env    ON servers(environment);
CREATE INDEX idx_servers_status ON servers(status);

CREATE TABLE resource_dirs (
  id         TEXT PRIMARY KEY,
  server_id  TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  rel_path   TEXT NOT NULL,
  purpose    TEXT NOT NULL DEFAULT 'generic'
               CHECK (purpose IN ('generic','releases','config','logs','current')),
  status     TEXT NOT NULL DEFAULT 'unknown'
               CHECK (status IN ('unknown','missing','present','created','error')),
  last_error TEXT,
  checked_at INTEGER,
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL,
  UNIQUE (server_id, rel_path)
);
CREATE INDEX idx_resource_dirs_server ON resource_dirs(server_id);

------------------------------------------------------------------------
-- repos & scans
------------------------------------------------------------------------
CREATE TABLE repos (
  id                 TEXT PRIMARY KEY,
  name               TEXT NOT NULL,
  url                TEXT NOT NULL,
  fixture_path       TEXT NOT NULL,
  default_branch     TEXT NOT NULL DEFAULT 'main',
  project_type       TEXT NOT NULL DEFAULT 'unknown'
                       CHECK (project_type IN ('unknown','node','go','docker','generic')),
  build_command      TEXT,
  current_version    TEXT,
  current_history_id TEXT,
  scan_status        TEXT NOT NULL DEFAULT 'idle'
                       CHECK (scan_status IN ('idle','scanning','success','failed')),
  created_at         INTEGER NOT NULL,
  updated_at         INTEGER NOT NULL
);
CREATE INDEX idx_repos_scan_status ON repos(scan_status);

CREATE TABLE scan_results (
  id            TEXT PRIMARY KEY,
  repo_id       TEXT NOT NULL REFERENCES repos(id) ON DELETE CASCADE,
  job_id        TEXT,
  status        TEXT NOT NULL CHECK (status IN ('success','failed')),
  project_type  TEXT NOT NULL DEFAULT 'unknown'
                  CHECK (project_type IN ('unknown','node','go','docker','generic')),
  branch        TEXT,
  commit_sha    TEXT,
  commit_msg    TEXT,
  build_command TEXT,
  detected      TEXT NOT NULL DEFAULT '{}',
  error_reason  TEXT,
  started_at    INTEGER NOT NULL,
  finished_at   INTEGER,
  created_at    INTEGER NOT NULL
);
CREATE INDEX idx_scan_results_repo ON scan_results(repo_id, created_at);

------------------------------------------------------------------------
-- jobs (release / rollback / auto_update / scan) + steps + logs
------------------------------------------------------------------------
CREATE TABLE jobs (
  id                  TEXT PRIMARY KEY,
  type                TEXT NOT NULL CHECK (type IN ('release','auto_update','rollback','scan')),
  repo_id             TEXT REFERENCES repos(id)   ON DELETE SET NULL,
  server_id           TEXT REFERENCES servers(id) ON DELETE SET NULL,
  environment         TEXT,
  status              TEXT NOT NULL DEFAULT 'created'
                        CHECK (status IN ('created','pending_approval','queued','running',
                                          'success','failed','watching','commit_detected',
                                          'rejected','cancelled')),
  trigger             TEXT NOT NULL DEFAULT 'manual'
                        CHECK (trigger IN ('manual','auto','simulate','scan')),
  requires_approval   INTEGER NOT NULL DEFAULT 0,
  prod_confirmed      INTEGER NOT NULL DEFAULT 0,
  target_version      TEXT,
  rollback_history_id TEXT,
  created_by_role     TEXT,
  error_reason        TEXT,
  created_at          INTEGER NOT NULL,
  updated_at          INTEGER NOT NULL,
  started_at          INTEGER,
  finished_at         INTEGER
);
CREATE INDEX idx_jobs_status ON jobs(status);
CREATE INDEX idx_jobs_repo   ON jobs(repo_id, created_at);
CREATE INDEX idx_jobs_type   ON jobs(type, created_at);

CREATE TABLE job_steps (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  job_id      TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
  seq         INTEGER NOT NULL,
  name        TEXT NOT NULL,
  status      TEXT NOT NULL DEFAULT 'pending'
                CHECK (status IN ('pending','running','success','failed','skipped')),
  started_at  INTEGER,
  finished_at INTEGER,
  error       TEXT,
  UNIQUE (job_id, seq)
);

CREATE TABLE job_logs (
  id      INTEGER PRIMARY KEY AUTOINCREMENT,
  job_id  TEXT NOT NULL REFERENCES jobs(id) ON DELETE CASCADE,
  seq     INTEGER NOT NULL,
  ts      INTEGER NOT NULL,
  level   TEXT NOT NULL DEFAULT 'info' CHECK (level IN ('debug','info','warn','error')),
  step    TEXT,
  message TEXT NOT NULL,
  UNIQUE (job_id, seq)
);
CREATE INDEX idx_job_logs_job ON job_logs(job_id, seq);

------------------------------------------------------------------------
-- release history & auto-update policies
------------------------------------------------------------------------
CREATE TABLE release_history (
  id         TEXT PRIMARY KEY,
  repo_id    TEXT NOT NULL REFERENCES repos(id) ON DELETE CASCADE,
  server_id  TEXT REFERENCES servers(id) ON DELETE SET NULL,
  job_id     TEXT,
  version    TEXT NOT NULL,
  commit_sha TEXT,
  status     TEXT NOT NULL DEFAULT 'success'
               CHECK (status IN ('success','failed','rolled_back')),
  is_current INTEGER NOT NULL DEFAULT 0,
  note       TEXT,
  created_at INTEGER NOT NULL
);
CREATE INDEX idx_release_history_repo ON release_history(repo_id, created_at);

CREATE TABLE auto_update_policies (
  id                TEXT PRIMARY KEY,
  repo_id           TEXT NOT NULL UNIQUE REFERENCES repos(id) ON DELETE CASCADE,
  server_id         TEXT REFERENCES servers(id) ON DELETE SET NULL,
  is_enabled        INTEGER NOT NULL DEFAULT 0,
  requires_approval INTEGER NOT NULL DEFAULT 1,
  branch            TEXT NOT NULL DEFAULT 'main',
  last_commit_sha   TEXT,
  created_at        INTEGER NOT NULL,
  updated_at        INTEGER NOT NULL
);

------------------------------------------------------------------------
-- config files & versions
------------------------------------------------------------------------
CREATE TABLE config_files (
  id                 TEXT PRIMARY KEY,
  server_id          TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  rel_path           TEXT NOT NULL,
  format             TEXT NOT NULL CHECK (format IN ('yaml','env')),
  current_version_id TEXT,                         -- soft pointer (no FK), maintained in tx
  created_at         INTEGER NOT NULL,
  updated_at         INTEGER NOT NULL,
  UNIQUE (server_id, rel_path)
);

CREATE TABLE config_versions (
  id             TEXT PRIMARY KEY,
  config_file_id TEXT NOT NULL REFERENCES config_files(id) ON DELETE CASCADE,
  version_no     INTEGER NOT NULL,
  content        TEXT NOT NULL,
  secret_paths   TEXT NOT NULL DEFAULT '[]',
  author_role    TEXT,
  comment        TEXT,
  created_at     INTEGER NOT NULL,
  UNIQUE (config_file_id, version_no)
);

------------------------------------------------------------------------
-- terminal sessions & history (per server, cwd persisted)
------------------------------------------------------------------------
CREATE TABLE terminal_sessions (
  id         TEXT PRIMARY KEY,
  server_id  TEXT NOT NULL UNIQUE REFERENCES servers(id) ON DELETE CASCADE,
  cwd        TEXT NOT NULL DEFAULT '~',
  created_at INTEGER NOT NULL,
  updated_at INTEGER NOT NULL
);

CREATE TABLE terminal_history (
  id         INTEGER PRIMARY KEY AUTOINCREMENT,
  session_id TEXT NOT NULL REFERENCES terminal_sessions(id) ON DELETE CASCADE,
  server_id  TEXT NOT NULL,
  seq        INTEGER NOT NULL,
  ts         INTEGER NOT NULL,
  command    TEXT NOT NULL,
  output     TEXT,
  blocked    INTEGER NOT NULL DEFAULT 0,
  role       TEXT,
  UNIQUE (session_id, seq)
);
CREATE INDEX idx_terminal_history_session ON terminal_history(session_id, seq);

------------------------------------------------------------------------
-- audit log & application logs
------------------------------------------------------------------------
CREATE TABLE audit_log (
  id          INTEGER PRIMARY KEY AUTOINCREMENT,
  ts          INTEGER NOT NULL,
  actor_role  TEXT,
  session_id  TEXT,
  action      TEXT NOT NULL,
  target_type TEXT,
  target_id   TEXT,
  outcome     TEXT NOT NULL DEFAULT 'allowed'
                CHECK (outcome IN ('allowed','denied','blocked','failed')),
  reason      TEXT,
  before      TEXT,
  after       TEXT,
  request_id  TEXT,
  ip          TEXT,
  meta        TEXT
);
CREATE INDEX idx_audit_log_ts     ON audit_log(ts);
CREATE INDEX idx_audit_log_action ON audit_log(action, ts);

CREATE TABLE app_logs (
  id        INTEGER PRIMARY KEY AUTOINCREMENT,
  ts        INTEGER NOT NULL,
  level     TEXT NOT NULL DEFAULT 'info' CHECK (level IN ('debug','info','warn','error')),
  source    TEXT,
  server_id TEXT,
  message   TEXT NOT NULL
);
CREATE INDEX idx_app_logs_ts ON app_logs(ts);
