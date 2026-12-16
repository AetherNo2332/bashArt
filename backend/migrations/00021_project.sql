-- Domain: project. Owns the project head: owner, name, archive status and the
-- business revision used by the project write gate. Cross-domain ids are stored
-- as indexed values only; this schema never links other domains' tables.

CREATE TABLE IF NOT EXISTS project_projects (
  id                  TEXT PRIMARY KEY,
  owner_user_id       TEXT NOT NULL,
  name                TEXT NOT NULL,
  status              TEXT NOT NULL,
  revision            BIGINT NOT NULL DEFAULT 1,
  write_claims        INTEGER NOT NULL DEFAULT 0,
  create_key          TEXT NOT NULL DEFAULT '',
  create_fingerprint  TEXT NOT NULL DEFAULT '',
  created_at          TEXT NOT NULL,
  updated_at          TEXT NOT NULL,
  archived_at         TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_project_projects_owner_created
  ON project_projects (owner_user_id, created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_project_projects_owner_status
  ON project_projects (owner_user_id, status);

-- Idempotent create: a non-empty client key is unique per owner. Empty keys
-- are not deduplicated, hence the partial index.
CREATE UNIQUE INDEX IF NOT EXISTS idx_project_projects_owner_create_key
  ON project_projects (owner_user_id, create_key)
  WHERE create_key <> '';
