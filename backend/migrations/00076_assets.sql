-- 00076_assets: immutable storage-location snapshot table plus the resource
-- binding column that freezes a resource's location at creation.
--
-- Ownership: capability/assets. storage_locations owns physical placement
-- snapshots (provider, endpoint, bucket, path prefix, CDN and any encrypted
-- credential copy); resources owns the stored object state. There are no
-- cross-domain keys declared: owner_id is an opaque indexed value the owning
-- side validates through its own invariants.
--
-- Snapshot semantics:
--   * A location row is an immutable snapshot of one provider/endpoint/bucket/
--     prefix/CDN configuration. Switching provider or rebinding a user does not
--     overwrite or delete the old row: the previous active row is set inactive
--     (active = 0) and a new active row is created.
--   * A location that still backs a resource must not be deleted; it can only
--     be deactivated. Reads resolve through the snapshot bound to the resource,
--     not through the current live configuration.
--   * Credential rotation updates value_json in place on the same row ID; the
--     credential copy is an enc:v1: ciphertext (foundation/credential). It does
--     not create a second location for the same placement.
--   * scope      platform | user. platform rows carry owner_id = ''; user rows
--                carry the owning user id.
--   * provider   local | aliyun | tencent | qiniu | volcengine | s3.
--   * location_digest  fingerprint of the placement configuration (schema,
--                endpoint, bucket, path prefix, CDN, ...).
--   * value_json  location value snapshot; holds the encrypted credential copy
--                when present.
--   * tested_digest / tested_at  digest and RFC3339 UTC timestamp of the last
--                successful connectivity test; empty when untested.
--   * active     1 = currently active; within one (scope, owner_id, provider)
--                several historical rows may coexist, and at most one is active.
--
-- Bound resource semantics:
--   resources.storage_location_id pins the location the resource was created
--   against. Resources created before this migration keep the default ''
--   (unbound). The read path resolves an unbound legacy resource from the
--   resource's own provider/endpoint/bucket facts, or marks it legacy; it must
--   not fabricate a location, and missing credentials must surface as a
--   classified error instead of silently falling back to the current provider.
--
-- Portable SQLite + Postgres: plain DDL with IF NOT EXISTS guards, plain ALTER
-- TABLE ADD COLUMN and plain CREATE INDEX IF NOT EXISTS; no partial index and
-- no dialect-specific syntax.

CREATE TABLE IF NOT EXISTS storage_locations (
  id              TEXT PRIMARY KEY,
  scope           TEXT NOT NULL CHECK (scope IN ('platform', 'user')),
  owner_id        TEXT NOT NULL DEFAULT '',
  provider        TEXT NOT NULL,
  location_digest TEXT NOT NULL,
  value_json      TEXT NOT NULL DEFAULT '',
  tested_digest   TEXT NOT NULL DEFAULT '',
  tested_at       TEXT NOT NULL DEFAULT '',
  active          INTEGER NOT NULL DEFAULT 0,
  created_at      TEXT NOT NULL,
  updated_at      TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_storage_locations_scope_owner_provider_digest
  ON storage_locations (scope, owner_id, provider, location_digest);

CREATE INDEX IF NOT EXISTS idx_storage_locations_scope_owner_active
  ON storage_locations (scope, owner_id, active);

ALTER TABLE resources ADD COLUMN storage_location_id TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_resources_storage_location
  ON resources (storage_location_id);
