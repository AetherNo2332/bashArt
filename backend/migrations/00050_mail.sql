-- Capability: mail. Owns the outbound delivery log (email_logs): one row per
-- delivery attempt, pruned after 90 days by the mail retention sweep.

CREATE TABLE IF NOT EXISTS email_logs (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL DEFAULT '',
  to_address TEXT NOT NULL DEFAULT '',
  template   TEXT NOT NULL DEFAULT '',
  subject    TEXT NOT NULL DEFAULT '',
  status     TEXT NOT NULL DEFAULT 'queued',
  error      TEXT NOT NULL DEFAULT '',
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_email_logs_created_at ON email_logs (created_at);