-- Capability: audit. Owner of the append-only administrative ledger.
-- No statement here may rewrite or delete a recorded action.

CREATE TABLE IF NOT EXISTS admin_audit_events (
  id            TEXT PRIMARY KEY,
  actor_user_id TEXT NOT NULL,
  action        TEXT NOT NULL,
  target_type   TEXT NOT NULL,
  target_id     TEXT NOT NULL DEFAULT '',
  summary       TEXT NOT NULL DEFAULT '',
  metadata_json TEXT NOT NULL DEFAULT '{}',
  created_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_admin_audit_events_created_at
  ON admin_audit_events (created_at DESC);

CREATE INDEX IF NOT EXISTS idx_admin_audit_events_actor
  ON admin_audit_events (actor_user_id, created_at DESC);

CREATE INDEX IF NOT EXISTS idx_admin_audit_events_target
  ON admin_audit_events (target_type, target_id, created_at DESC);
