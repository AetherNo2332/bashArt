-- Domain: drama. Owns the append-only creative version ledger (characters,
-- styling, script, paragraph script, storyboard, prompt), the paragraph and
-- shot projections, pinned reference asset versions and the current/stale cuts.
-- Cross-domain asset ids are stored as indexed values only.

CREATE TABLE IF NOT EXISTS drama_characters (
  id          TEXT PRIMARY KEY,
  work_id     TEXT NOT NULL,
  name        TEXT NOT NULL,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_characters_work_name ON drama_characters (work_id, name);

CREATE TABLE IF NOT EXISTS drama_versions (
  id            TEXT PRIMARY KEY,
  work_id       TEXT NOT NULL,
  episode_id    TEXT NOT NULL DEFAULT '',
  subject_kind  TEXT NOT NULL,
  subject_id    TEXT NOT NULL,
  version       INTEGER NOT NULL,
  payload_json  TEXT NOT NULL DEFAULT '{}',
  content_hash  TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_versions_subject_version ON drama_versions (subject_kind, subject_id, version);
CREATE INDEX IF NOT EXISTS idx_drama_versions_work ON drama_versions (work_id, episode_id);

CREATE TABLE IF NOT EXISTS drama_paragraphs (
  id          TEXT PRIMARY KEY,
  work_id     TEXT NOT NULL,
  episode_id  TEXT NOT NULL,
  idx         INTEGER NOT NULL,
  title       TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_paragraphs_episode_idx ON drama_paragraphs (episode_id, idx);

CREATE TABLE IF NOT EXISTS drama_shots (
  id                TEXT PRIMARY KEY,
  work_id           TEXT NOT NULL,
  episode_id        TEXT NOT NULL,
  paragraph_id      TEXT NOT NULL DEFAULT '',
  idx               INTEGER NOT NULL,
  duration_seconds  INTEGER NOT NULL DEFAULT 0,
  status            TEXT NOT NULL DEFAULT 'pending',
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_shots_episode_idx ON drama_shots (episode_id, idx);
CREATE INDEX IF NOT EXISTS idx_drama_shots_work ON drama_shots (work_id);

CREATE TABLE IF NOT EXISTS drama_reference_bindings (
  id                TEXT PRIMARY KEY,
  work_id           TEXT NOT NULL,
  episode_id        TEXT NOT NULL,
  shot_id           TEXT NOT NULL,
  kind              TEXT NOT NULL,
  role              TEXT NOT NULL DEFAULT '',
  ordinal           INTEGER NOT NULL,
  asset_id          TEXT NOT NULL,
  asset_version     INTEGER NOT NULL,
  asset_version_id  TEXT NOT NULL DEFAULT '',
  resource_id       TEXT NOT NULL DEFAULT '',
  created_at        TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_reference_bindings_slot ON drama_reference_bindings (shot_id, kind, role, ordinal);
CREATE INDEX IF NOT EXISTS idx_drama_reference_bindings_episode ON drama_reference_bindings (episode_id);

CREATE TABLE IF NOT EXISTS drama_cuts (
  id                 TEXT PRIMARY KEY,
  work_id            TEXT NOT NULL,
  episode_id         TEXT NOT NULL,
  shot_id            TEXT NOT NULL DEFAULT '',
  kind               TEXT NOT NULL,
  asset_id           TEXT NOT NULL,
  asset_version      INTEGER NOT NULL,
  resource_id        TEXT NOT NULL,
  duration_millis    BIGINT NOT NULL DEFAULT 0,
  state              TEXT NOT NULL DEFAULT 'current',
  prompt_version_id  TEXT NOT NULL DEFAULT '',
  source_hash        TEXT NOT NULL DEFAULT '',
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_drama_cuts_episode_state ON drama_cuts (episode_id, state);
CREATE INDEX IF NOT EXISTS idx_drama_cuts_shot ON drama_cuts (shot_id);
