-- 0007_terminal_recordings.sql — full session recording for real (ssh) PTY
-- terminals: one row per session, frames appended as they stream. Mock sandbox
-- terminals keep using terminal_history.

CREATE TABLE terminal_recordings (
  id          TEXT PRIMARY KEY,
  server_id   TEXT NOT NULL REFERENCES servers(id) ON DELETE CASCADE,
  actor_user  TEXT NOT NULL DEFAULT '',
  actor_role  TEXT NOT NULL DEFAULT '',
  started_at  INTEGER NOT NULL,
  finished_at INTEGER,
  created_at  INTEGER NOT NULL
);
CREATE INDEX idx_term_rec_server ON terminal_recordings(server_id, started_at);

CREATE TABLE terminal_recording_frames (
  id           INTEGER PRIMARY KEY AUTOINCREMENT,
  recording_id TEXT NOT NULL REFERENCES terminal_recordings(id) ON DELETE CASCADE,
  seq          INTEGER NOT NULL,
  at_ms        INTEGER NOT NULL,           -- offset from session start
  stream       TEXT NOT NULL CHECK (stream IN ('in','out')),
  data         TEXT NOT NULL               -- base64 chunk
);
CREATE INDEX idx_term_rec_frames ON terminal_recording_frames(recording_id, seq);
