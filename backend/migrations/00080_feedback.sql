-- Capability: feedback. Owns the user feedback inbox rows with optimistic
-- revision control. All timestamps are UTC RFC3339Nano TEXT written through
-- foundation/sqldb.TimeText / NullableTime.

CREATE TABLE IF NOT EXISTS user_feedbacks (
  id          TEXT PRIMARY KEY,
  user_id     TEXT NOT NULL,
  category    TEXT NOT NULL DEFAULT 'other',
  title       TEXT NOT NULL,
  content     TEXT NOT NULL,
  status      TEXT NOT NULL DEFAULT 'open',
  admin_reply TEXT NOT NULL DEFAULT '',
  replied_by  TEXT NOT NULL DEFAULT '',
  replied_at  TEXT,
  archived_at TEXT,
  revision    INTEGER NOT NULL DEFAULT 1,
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_user_feedbacks_user_created
  ON user_feedbacks (user_id, created_at DESC, id DESC);

CREATE INDEX IF NOT EXISTS idx_user_feedbacks_status_created
  ON user_feedbacks (status, category, created_at DESC, id DESC);
