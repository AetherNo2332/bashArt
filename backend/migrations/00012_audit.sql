-- Capability: audit. Accountability fields on the append-only administrative
-- ledger: the operator's reason plus the request/trace correlation keys.
--
-- Existing rows stay readable: every new column has an empty-string default,
-- so an old entry simply carries no reason or correlation id. No existing
-- table or row is rewritten.

ALTER TABLE admin_audit_events ADD COLUMN reason TEXT NOT NULL DEFAULT '';
ALTER TABLE admin_audit_events ADD COLUMN request_id TEXT NOT NULL DEFAULT '';
ALTER TABLE admin_audit_events ADD COLUMN trace_id TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_admin_audit_events_request_id
  ON admin_audit_events (request_id);

CREATE INDEX IF NOT EXISTS idx_admin_audit_events_trace_id
  ON admin_audit_events (trace_id);
