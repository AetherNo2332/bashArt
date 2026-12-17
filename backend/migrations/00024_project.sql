-- Domain: project. Owns the write-gate ledger and deletion barrier. Claims are
-- not tasks or leases of the task capability: they only record that a project
-- content write or a project deletion is in flight, so archive/delete cannot
-- race an admitted write.

CREATE TABLE IF NOT EXISTS project_write_claims (
  id             TEXT PRIMARY KEY,
  project_id     TEXT NOT NULL,
  owner_user_id  TEXT NOT NULL,
  revision       BIGINT NOT NULL,
  kind           TEXT NOT NULL,
  target_id      TEXT NOT NULL DEFAULT '',
  state          TEXT NOT NULL DEFAULT 'open',
  expires_at     TEXT NOT NULL,
  created_at     TEXT NOT NULL,
  closed_at      TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_project_write_claims_project_state
  ON project_write_claims (project_id, state);

CREATE TABLE IF NOT EXISTS project_delete_claims (
  project_id     TEXT PRIMARY KEY,
  owner_user_id  TEXT NOT NULL,
  claim_id       TEXT NOT NULL,
  created_at     TEXT NOT NULL
);

-- Durable release outbox for asset reference ids whose project binding is
-- already gone. The assets ledger is the only owner of the reference count;
-- the project row is removed first and the release is retried until the
-- assets-owned ledger confirms it.
CREATE TABLE IF NOT EXISTS project_reference_releases (
  id             TEXT PRIMARY KEY,
  project_id     TEXT NOT NULL,
  owner_user_id  TEXT NOT NULL,
  ref_id         TEXT NOT NULL,
  resource_id    TEXT NOT NULL,
  asset_id       TEXT NOT NULL,
  version_id     TEXT NOT NULL,
  state          TEXT NOT NULL DEFAULT 'pending',
  created_at     TEXT NOT NULL,
  released_at    TEXT NOT NULL DEFAULT ''
);

CREATE INDEX IF NOT EXISTS idx_project_reference_releases_project
  ON project_reference_releases (project_id, state);
