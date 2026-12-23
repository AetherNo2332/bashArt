-- Capability: skills. Owns the skill marketplace catalog, immutable versions,
-- package files, per-user library states/categories, curation taxonomy, and
-- agent default skill assignments. Zero cross-domain foreign keys.

CREATE TABLE IF NOT EXISTS skills (
  id                 TEXT PRIMARY KEY,
  slug               TEXT NOT NULL DEFAULT '',
  owner_user_id      TEXT NOT NULL,
  scope              TEXT NOT NULL DEFAULT 'user' CHECK (scope IN ('system', 'marketplace', 'user')),
  name               TEXT NOT NULL,
  summary            TEXT NOT NULL DEFAULT '',
  status             TEXT NOT NULL DEFAULT 'draft' CHECK (status IN ('draft', 'published', 'disabled')),
  tags_json          TEXT NOT NULL DEFAULT '[]',
  icon_resource_id   TEXT NOT NULL DEFAULT '',
  category_id        TEXT NOT NULL DEFAULT '',
  current_version_id TEXT NOT NULL DEFAULT '',
  version_label      TEXT NOT NULL DEFAULT 'v1',
  file_count         INTEGER NOT NULL DEFAULT 0,
  total_bytes        BIGINT NOT NULL DEFAULT 0,
  revision           BIGINT NOT NULL DEFAULT 1,
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_skills_slug
  ON skills (slug) WHERE slug <> '';
CREATE INDEX IF NOT EXISTS idx_skills_owner ON skills (owner_user_id, updated_at DESC);
CREATE INDEX IF NOT EXISTS idx_skills_scope_status ON skills (scope, status, updated_at DESC);

CREATE TABLE IF NOT EXISTS skill_versions (
  id            TEXT PRIMARY KEY,
  skill_id      TEXT NOT NULL,
  version_label TEXT NOT NULL,
  summary       TEXT NOT NULL DEFAULT '',
  created_by    TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_skill_versions_skill
  ON skill_versions (skill_id, created_at DESC);

CREATE TABLE IF NOT EXISTS skill_files (
  id         TEXT PRIMARY KEY,
  skill_id   TEXT NOT NULL,
  version_id TEXT NOT NULL,
  path       TEXT NOT NULL,
  content    TEXT NOT NULL DEFAULT '',
  mime_type  TEXT NOT NULL DEFAULT 'text/plain; charset=utf-8',
  size_bytes BIGINT NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL,
  UNIQUE (version_id, path)
);

CREATE INDEX IF NOT EXISTS idx_skill_files_skill
  ON skill_files (skill_id);

CREATE TABLE IF NOT EXISTS user_skill_states (
  user_id             TEXT NOT NULL,
  skill_id            TEXT NOT NULL,
  is_favorite         INTEGER NOT NULL DEFAULT 0,
  is_added            INTEGER NOT NULL DEFAULT 0,
  library_category_id TEXT NOT NULL DEFAULT '',
  agent_mode          TEXT NOT NULL DEFAULT '',
  updated_at          TEXT NOT NULL,
  PRIMARY KEY (user_id, skill_id)
);

CREATE INDEX IF NOT EXISTS idx_user_skill_states_skill
  ON user_skill_states (skill_id);

CREATE TABLE IF NOT EXISTS skill_library_categories (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  name       TEXT NOT NULL,
  sort_order INTEGER NOT NULL DEFAULT 0,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_skill_library_categories_user
  ON skill_library_categories (user_id, sort_order ASC, name ASC);

CREATE TABLE IF NOT EXISTS skill_curation_settings (
  id         INTEGER PRIMARY KEY CHECK (id = 1),
  revision   BIGINT NOT NULL DEFAULT 1,
  updated_by TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS skill_curation_roots (
  id         TEXT PRIMARY KEY,
  root_tag   TEXT NOT NULL DEFAULT '',
  label      TEXT NOT NULL,
  icon       TEXT NOT NULL DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0,
  enabled    INTEGER NOT NULL DEFAULT 1
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_skill_curation_roots_tag
  ON skill_curation_roots (root_tag) WHERE root_tag <> '';

CREATE TABLE IF NOT EXISTS skill_curation_categories (
  id         TEXT PRIMARY KEY,
  root_tag   TEXT NOT NULL,
  name       TEXT NOT NULL,
  sort_order INTEGER NOT NULL DEFAULT 0,
  enabled    INTEGER NOT NULL DEFAULT 1
);

CREATE INDEX IF NOT EXISTS idx_skill_curation_categories_root
  ON skill_curation_categories (root_tag, sort_order ASC);

CREATE TABLE IF NOT EXISTS skill_curation_assignments (
  skill_id    TEXT NOT NULL,
  root_tag    TEXT NOT NULL,
  category_id TEXT NOT NULL DEFAULT '',
  PRIMARY KEY (skill_id, root_tag, category_id)
);

CREATE INDEX IF NOT EXISTS idx_skill_curation_assignments_root_cat
  ON skill_curation_assignments (root_tag, category_id);

CREATE TABLE IF NOT EXISTS skill_agent_defaults (
  scope      TEXT NOT NULL CHECK (scope IN ('global', 'canvas', 'drama')),
  skill_id   TEXT NOT NULL,
  version_id TEXT NOT NULL DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0,
  enabled    INTEGER NOT NULL DEFAULT 1,
  revision   BIGINT NOT NULL DEFAULT 1,
  updated_by TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL,
  PRIMARY KEY (scope, skill_id)
);
