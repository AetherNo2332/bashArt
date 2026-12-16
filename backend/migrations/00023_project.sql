-- Domain: project. Append-only project history and audit ledger. Rows are
-- written in the same transaction as the project mutation they describe; the
-- archive path never deletes them. Task completion may append a history note
-- after archive without changing project content or revision.

CREATE TABLE IF NOT EXISTS project_events (
  id             TEXT PRIMARY KEY,
  project_id     TEXT NOT NULL,
  owner_user_id  TEXT NOT NULL,
  revision       BIGINT NOT NULL DEFAULT 0,
  actor_user_id  TEXT NOT NULL,
  action         TEXT NOT NULL,
  target_type    TEXT NOT NULL DEFAULT '',
  target_id      TEXT NOT NULL DEFAULT '',
  summary        TEXT NOT NULL DEFAULT '',
  metadata_json  TEXT NOT NULL DEFAULT '{}',
  created_at     TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_project_events_project_created
  ON project_events (project_id, created_at, id);
