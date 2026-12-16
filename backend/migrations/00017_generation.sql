-- Capability: generation. The generation engine is stateless; this small cache
-- records immutable capability-profile projections that a consumer may persist
-- alongside a task. It is deliberately not a second task table.

CREATE TABLE IF NOT EXISTS generation_capability_cache (
  id                 TEXT PRIMARY KEY,
  capability         TEXT NOT NULL DEFAULT '',
  capability_version BIGINT NOT NULL DEFAULT 0,
  spec_json          TEXT NOT NULL DEFAULT '{}',
  created_at         TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_generation_capability_cache_identity
  ON generation_capability_cache (capability, capability_version);
CREATE INDEX IF NOT EXISTS idx_generation_capability_cache_created
  ON generation_capability_cache (created_at);
