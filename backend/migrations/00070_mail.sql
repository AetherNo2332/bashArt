-- Capability: mail. Revision counter for the single mail_config row.
-- Each create / update bumps the revision so the admin write receipt can echo
-- the persisted version instead of a hard-coded placeholder. Existing rows
-- seed at 1; the ownership of mail_config stays with mail (see 00054_mail.sql).

ALTER TABLE mail_config ADD COLUMN revision INTEGER NOT NULL DEFAULT 1;
