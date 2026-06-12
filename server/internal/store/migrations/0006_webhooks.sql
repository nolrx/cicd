-- 0006_webhooks.sql — real auto-update triggers: per-repo webhook secret for
-- HMAC-verified push events (GitHub X-Hub-Signature-256 / GitLab token), and
-- new job trigger values ('poll' from the scheduler, 'webhook' from push
-- events). SQLite cannot alter CHECK constraints, so jobs is rebuilt.

ALTER TABLE repos ADD COLUMN webhook_secret TEXT NOT NULL DEFAULT '';

CREATE TABLE jobs_new (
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
                        CHECK (trigger IN ('manual','auto','simulate','scan','poll','webhook')),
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
INSERT INTO jobs_new SELECT * FROM jobs;
DROP TABLE jobs;
ALTER TABLE jobs_new RENAME TO jobs;
CREATE INDEX idx_jobs_status ON jobs(status);
CREATE INDEX idx_jobs_repo   ON jobs(repo_id, created_at);
CREATE INDEX idx_jobs_type   ON jobs(type, created_at);
