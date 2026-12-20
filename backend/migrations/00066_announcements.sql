-- Capability: announcements. Owns the system announcement rows and the
-- per-user read marks. Announcement image pointers are stored as an assets
-- resource id; this migration does not open any upload storage of its own.
-- The feed joins the announcement listing against the caller's read mark so it
-- can report read / unread state without a second per-user copy.

CREATE TABLE IF NOT EXISTS announcements (
  id                TEXT PRIMARY KEY,
  title             TEXT NOT NULL,
  content           TEXT NOT NULL DEFAULT '',
  image_resource_id TEXT NOT NULL DEFAULT '',
  level             TEXT NOT NULL DEFAULT 'info',
  pinned            INTEGER NOT NULL DEFAULT 0,
  status            TEXT NOT NULL DEFAULT 'active',
  created_by        TEXT NOT NULL DEFAULT '',
  published_at      TEXT NOT NULL,
  closed_at         TEXT,
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_announcements_status
  ON announcements (status, pinned DESC, published_at DESC);

CREATE TABLE IF NOT EXISTS user_announcement_reads (
  announcement_id TEXT NOT NULL,
  user_id          TEXT NOT NULL,
  read_at          TEXT NOT NULL,
  PRIMARY KEY (announcement_id, user_id)
);

CREATE INDEX IF NOT EXISTS idx_user_announcement_reads_user
  ON user_announcement_reads (user_id);
