-- Capability: announcements. Revision counters for announcement rows and banner
-- rows. Each create / update / close bumps the revision so the admin write
-- receipt can echo the persisted version instead of a hard-coded placeholder.
-- Existing rows seed at 1; table ownership stays with announcements
-- (see 00066_announcements.sql and 00067_announcements.sql).

ALTER TABLE announcements ADD COLUMN revision INTEGER NOT NULL DEFAULT 1;
ALTER TABLE banner_announcements ADD COLUMN revision INTEGER NOT NULL DEFAULT 1;
