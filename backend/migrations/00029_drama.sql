-- Domain: drama. Owns the short-drama work, its imported chapters and the
-- episode catalog. project_id is an explicitly bound cross-domain value stored
-- as a plain indexed id; the independent work path leaves it empty.

CREATE TABLE IF NOT EXISTS drama_works (
  id                 TEXT PRIMARY KEY,
  owner_user_id      TEXT NOT NULL,
  project_id         TEXT NOT NULL DEFAULT '',
  title              TEXT NOT NULL,
  aspect_ratio       TEXT NOT NULL DEFAULT '9:16',
  language           TEXT NOT NULL DEFAULT 'zh-CN',
  mode               TEXT NOT NULL DEFAULT 'episode_confirm',
  concurrency        INTEGER NOT NULL DEFAULT 4,
  prompt_max_chars   INTEGER NOT NULL DEFAULT 2000,
  status             TEXT NOT NULL DEFAULT 'draft',
  phase              TEXT NOT NULL DEFAULT 'bible',
  revision           INTEGER NOT NULL DEFAULT 1,
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_drama_works_owner ON drama_works (owner_user_id, created_at);
CREATE INDEX IF NOT EXISTS idx_drama_works_project ON drama_works (project_id);

CREATE TABLE IF NOT EXISTS drama_chapters (
  id          TEXT PRIMARY KEY,
  work_id     TEXT NOT NULL,
  idx         INTEGER NOT NULL,
  title       TEXT NOT NULL DEFAULT '',
  content     TEXT NOT NULL,
  char_count  INTEGER NOT NULL DEFAULT 0,
  created_at  TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_chapters_work_idx ON drama_chapters (work_id, idx);

CREATE TABLE IF NOT EXISTS drama_episodes (
  id                    TEXT PRIMARY KEY,
  work_id               TEXT NOT NULL,
  idx                   INTEGER NOT NULL,
  title                 TEXT NOT NULL DEFAULT '',
  chapter_indexes_json  TEXT NOT NULL DEFAULT '[]',
  char_count            INTEGER NOT NULL DEFAULT 0,
  stage                 TEXT NOT NULL DEFAULT 'script',
  status                TEXT NOT NULL DEFAULT 'pending',
  confirmed_fingerprint TEXT NOT NULL DEFAULT '',
  confirmed_at          TEXT NOT NULL DEFAULT '',
  prompt_fingerprint    TEXT NOT NULL DEFAULT '',
  revision              INTEGER NOT NULL DEFAULT 1,
  created_at            TEXT NOT NULL,
  updated_at            TEXT NOT NULL
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_episodes_work_idx ON drama_episodes (work_id, idx);
CREATE INDEX IF NOT EXISTS idx_drama_episodes_work_stage ON drama_episodes (work_id, stage);

CREATE TABLE IF NOT EXISTS drama_episode_chapters (
  episode_id   TEXT NOT NULL,
  work_id      TEXT NOT NULL,
  chapter_id   TEXT NOT NULL,
  chapter_idx  INTEGER NOT NULL,
  PRIMARY KEY (episode_id, chapter_id)
);
CREATE UNIQUE INDEX IF NOT EXISTS ux_drama_episode_chapters_episode_idx ON drama_episode_chapters (episode_id, chapter_idx);
CREATE INDEX IF NOT EXISTS idx_drama_episode_chapters_work ON drama_episode_chapters (work_id);
