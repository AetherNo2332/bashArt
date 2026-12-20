-- Capability: announcements. Owns the persistent banner notification rows.
-- A banner is projected onto the public active axis only when its status is
-- active and the current time lies inside its configured window. Title runs
-- are stored as a JSON array of styled segments; the store serializes and
-- deserializes them inside the capability.

CREATE TABLE IF NOT EXISTS banner_announcements (
  id          TEXT PRIMARY KEY,
  title       TEXT NOT NULL,
  title_runs  TEXT NOT NULL DEFAULT '[]',
  notice_type TEXT NOT NULL DEFAULT 'notice',
  link        TEXT NOT NULL DEFAULT '',
  status      TEXT NOT NULL DEFAULT 'inactive',
  sort_order  INTEGER NOT NULL DEFAULT 0,
  starts_at   TEXT,
  ends_at     TEXT,
  created_by  TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_banner_announcements_active
  ON banner_announcements (status, sort_order ASC, created_at DESC);
