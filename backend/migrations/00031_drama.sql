-- Domain: drama. Owns version-bound confirmations (sample or per-episode).

CREATE TABLE IF NOT EXISTS drama_confirmations (
  id            TEXT PRIMARY KEY,
  work_id       TEXT NOT NULL,
  episode_id    TEXT NOT NULL,
  mode          TEXT NOT NULL,
  scope         TEXT NOT NULL,
  fingerprint   TEXT NOT NULL,
  confirmed_by  TEXT NOT NULL,
  created_at    TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_confirmations_episode_scope_fp
  ON drama_confirmations (episode_id, scope, fingerprint);
CREATE INDEX IF NOT EXISTS idx_drama_confirmations_episode ON drama_confirmations (episode_id, created_at);
