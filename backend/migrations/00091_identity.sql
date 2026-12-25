-- Capability: identity. Append-only daily login-activity ledger.
--
-- One row per (user_id, UTC natural day). The `day` column stores the UTC
-- calendar date as YYYY-MM-DD (lexicographic order equals chronological
-- order); login_count accumulates the successful logins recorded on that day,
-- and first_active_at / last_active_at bracket the day's first and last login.
--
-- This table measures login-active users only (a session minted on a
-- successful login). Business activity events — tasks, agent messages, canvas
-- touches, assets, resources — are owned by their own capabilities and are a
-- later extension; this ledger must not read another domain's tables.
--
-- The DDL is valid on both SQLite and PostgreSQL: plain TEXT / BIGINT columns,
-- one non-partial unique index and one secondary day index, no foreign keys.
CREATE TABLE IF NOT EXISTS user_activity_days (
  user_id         TEXT NOT NULL,
  day             TEXT NOT NULL,
  first_active_at TEXT,
  last_active_at  TEXT,
  login_count     BIGINT NOT NULL DEFAULT 0,
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_user_activity_days_user_day
  ON user_activity_days (user_id, day);
CREATE INDEX IF NOT EXISTS idx_user_activity_days_day
  ON user_activity_days (day);
