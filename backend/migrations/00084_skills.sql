-- Capability: skills. Expands skill_agent_defaults.scope CHECK constraint to
-- include 'platform' so platform/self agent sessions resolve platform defaults
-- directly (global -> platform -> user-added) without mapping platform->global.
--
-- Portable SQL: SQLite and PostgreSQL both support CREATE TABLE,
-- INSERT...SELECT, DROP TABLE, and ALTER TABLE ... RENAME TO verbatim.

CREATE TABLE skill_agent_defaults_new (
  scope      TEXT NOT NULL CHECK (scope IN ('global', 'canvas', 'drama', 'platform')),
  skill_id   TEXT NOT NULL,
  version_id TEXT NOT NULL DEFAULT '',
  sort_order INTEGER NOT NULL DEFAULT 0,
  enabled    INTEGER NOT NULL DEFAULT 1,
  revision   BIGINT NOT NULL DEFAULT 1,
  updated_by TEXT NOT NULL DEFAULT '',
  updated_at TEXT NOT NULL,
  PRIMARY KEY (scope, skill_id)
);

INSERT INTO skill_agent_defaults_new (
  scope, skill_id, version_id, sort_order, enabled, revision, updated_by, updated_at
)
SELECT
  scope, skill_id, version_id, sort_order, enabled, revision, updated_by, updated_at
FROM skill_agent_defaults;

DROP TABLE skill_agent_defaults;

ALTER TABLE skill_agent_defaults_new RENAME TO skill_agent_defaults;
