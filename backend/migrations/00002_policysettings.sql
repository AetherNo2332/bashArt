-- Capability: policysettings. Owner of the dynamic strategy and limit values.
-- Every process reads this table (or its version counter) instead of the process
-- environment; the Redis key bashart:policysettings:ver is a version broadcast.

CREATE TABLE IF NOT EXISTS system_settings (
  key         TEXT PRIMARY KEY,
  value_json  TEXT NOT NULL,
  updated_by  TEXT NOT NULL DEFAULT '',
  created_at  TEXT NOT NULL,
  updated_at  TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_system_settings_updated_at
  ON system_settings (updated_at DESC);
