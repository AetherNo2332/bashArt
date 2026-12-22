-- 00078_assets: optional background batch migration jobs that move an object
-- from one storage location snapshot to another.
--
-- Ownership: capability/assets. resource_id / user_id / location ids are
-- opaque indexed values the owning side validates through its own invariants;
-- no cross-domain keys are declared.
--
-- Migration semantics:
--   * A resource binding is rewritten only by an explicit migration job.
--     While the job is in flight the read path still resolves the resource
--     against its source location; the move does not touch the read path.
--   * On success the resource row's storage_location_id is switched to the
--     target location. The original object at the source location is kept
--     until its retention period elapses and is cleaned up by a separate
--     deletion pass; this table never deletes it automatically.
--   * On failure the resource keeps its source binding; the row records the
--     reason and remains eligible for a later retry.
--   * (resource_id, target_location_id) is unique: one resource has at most
--     one queued job per target location, so the same move cannot be queued
--     twice.
--
-- Object key semantics: when the move keeps the same object key on both sides
-- (the usual case), source_object_key / target_object_key stay '' and the
-- runner resolves the existing key from the source side. The two columns are
-- only filled when the relocated object lands under a different key on the
-- target side.
--
-- Portable SQLite + Postgres: plain DDL with IF NOT EXISTS guards and plain
-- CREATE INDEX IF NOT EXISTS; no partial index and no dialect-specific syntax.

CREATE TABLE IF NOT EXISTS storage_migration_jobs (
  id                 TEXT PRIMARY KEY,
  resource_id        TEXT NOT NULL,
  user_id            TEXT NOT NULL DEFAULT '',
  source_location_id TEXT NOT NULL,
  target_location_id TEXT NOT NULL,
  source_object_key  TEXT NOT NULL DEFAULT '',
  target_object_key  TEXT NOT NULL DEFAULT '',
  status             TEXT NOT NULL DEFAULT 'pending'
                     CHECK (status IN ('pending', 'running', 'succeeded', 'failed')),
  attempts           INTEGER NOT NULL DEFAULT 0,
  lease_owner        TEXT NOT NULL DEFAULT '',
  lease_expires_at   TEXT,
  next_attempt_at    TEXT NOT NULL,
  last_error         TEXT NOT NULL DEFAULT '',
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL,
  completed_at       TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_storage_migration_jobs_resource_target
  ON storage_migration_jobs (resource_id, target_location_id);

CREATE INDEX IF NOT EXISTS idx_storage_migration_jobs_claim
  ON storage_migration_jobs (status, next_attempt_at);

CREATE INDEX IF NOT EXISTS idx_storage_migration_jobs_source_location
  ON storage_migration_jobs (source_location_id);
