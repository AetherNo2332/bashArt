-- Capability: mail. Administrator-configured outbound transport row plus the
-- delivery-log audit columns the admin read axis projects.
--
-- mail_config holds one row only (id fixed 'single'). The SMTP password is
-- never projected back onto a display DTO; it is read exclusively through the
-- trusted assembly store port, the same credential separation channeladmin
-- applies to its own secrets.

CREATE TABLE IF NOT EXISTS mail_config (
  id          TEXT PRIMARY KEY,
  enabled     INTEGER NOT NULL DEFAULT 0,
  host        TEXT NOT NULL DEFAULT '',
  port        INTEGER NOT NULL DEFAULT 0,
  username    TEXT NOT NULL DEFAULT '',
  password    TEXT NOT NULL DEFAULT '',
  encryption  TEXT NOT NULL DEFAULT 'none',
  from_email  TEXT NOT NULL DEFAULT '',
  from_name   TEXT NOT NULL DEFAULT '',
  updated_by  TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);

-- Delivery-log audit columns: the admin log page shows the message kind, the
-- failing transport stage, the redacted reason, the round-trip cost and the
-- SMTP host that was dialed. Existing rows default to the empty / zero values.
ALTER TABLE email_logs ADD COLUMN purpose TEXT NOT NULL DEFAULT '';
ALTER TABLE email_logs ADD COLUMN stage TEXT NOT NULL DEFAULT '';
ALTER TABLE email_logs ADD COLUMN reason TEXT NOT NULL DEFAULT '';
ALTER TABLE email_logs ADD COLUMN duration_ms INTEGER NOT NULL DEFAULT 0;
ALTER TABLE email_logs ADD COLUMN smtp_host TEXT NOT NULL DEFAULT '';
