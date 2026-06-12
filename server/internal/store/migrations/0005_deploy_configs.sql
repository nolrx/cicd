-- 0005_deploy_configs.sql — per (repo, server) deployment context for real
-- releases: where to put releases on the target host, how to restart the
-- service, and how to verify health. Only consulted for driver='ssh' servers.

CREATE TABLE deploy_configs (
  id               TEXT PRIMARY KEY,
  repo_id          TEXT NOT NULL REFERENCES repos(id)   ON DELETE CASCADE,
  server_id        TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  deploy_path      TEXT NOT NULL,                 -- e.g. /srv/apps/shop-web
  restart_command  TEXT NOT NULL DEFAULT '',      -- e.g. sudo systemctl restart shop-web
  health_check_url TEXT NOT NULL DEFAULT '',      -- e.g. http://10.0.0.5:3000/healthz
  keep_releases    INTEGER NOT NULL DEFAULT 5,
  created_at       INTEGER NOT NULL,
  updated_at       INTEGER NOT NULL,
  UNIQUE (repo_id, server_id)
);
CREATE INDEX idx_deploy_configs_repo ON deploy_configs(repo_id);
