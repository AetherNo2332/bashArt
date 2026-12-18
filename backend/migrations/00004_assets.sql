-- Capability: assets. Owns stored objects, quota reservations, chunk sessions,
-- the deletion outbox and the asset catalog. All multi-instance state lives here
-- or in Redis; no upload session is kept in process memory.

CREATE TABLE IF NOT EXISTS resources (
  id                    TEXT PRIMARY KEY,
  user_id               TEXT NOT NULL,
  kind                  TEXT NOT NULL DEFAULT 'file',
  object_key            TEXT NOT NULL DEFAULT '',
  stored_bytes          BIGINT NOT NULL DEFAULT 0,
  ingest_mode           TEXT NOT NULL DEFAULT 'direct',
  playback_status       TEXT NOT NULL DEFAULT 'none',
  playback_object_key   TEXT NOT NULL DEFAULT '',
  thumbnail_status      TEXT NOT NULL DEFAULT 'none',
  upload_key            TEXT NOT NULL DEFAULT '',
  created_at            TEXT NOT NULL,
  updated_at            TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_resources_user_upload_key ON resources (user_id, upload_key) WHERE upload_key <> '';
CREATE INDEX IF NOT EXISTS idx_resources_user ON resources (user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS resource_deletion_jobs (
  id               TEXT PRIMARY KEY,
  resource_id      TEXT NOT NULL,
  user_id          TEXT NOT NULL DEFAULT '',
  object_key       TEXT NOT NULL DEFAULT '',
  status           TEXT NOT NULL DEFAULT 'pending',
  attempts         INTEGER NOT NULL DEFAULT 0,
  lease_owner      TEXT NOT NULL DEFAULT '',
  lease_expires_at TEXT,
  next_attempt_at  TEXT NOT NULL,
  last_error       TEXT NOT NULL DEFAULT '',
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_resource_deletion_jobs_resource ON resource_deletion_jobs (resource_id);
CREATE INDEX IF NOT EXISTS idx_resource_deletion_jobs_claim
  ON resource_deletion_jobs (status, next_attempt_at);

CREATE TABLE IF NOT EXISTS resource_offload_jobs (
  id               TEXT PRIMARY KEY,
  resource_id      TEXT NOT NULL,
  user_id          TEXT NOT NULL DEFAULT '',
  local_path       TEXT NOT NULL DEFAULT '',
  status           TEXT NOT NULL DEFAULT 'pending',
  attempts         INTEGER NOT NULL DEFAULT 0,
  lease_owner      TEXT NOT NULL DEFAULT '',
  lease_expires_at TEXT,
  next_attempt_at  TEXT NOT NULL,
  last_error       TEXT NOT NULL DEFAULT '',
  created_at       TEXT NOT NULL,
  updated_at       TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_resource_offload_jobs_claim
  ON resource_offload_jobs (status, next_attempt_at);

CREATE TABLE IF NOT EXISTS upload_reservations (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  size       BIGINT NOT NULL,
  day        TEXT NOT NULL,
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_upload_reservations_user_day ON upload_reservations (user_id, day);
CREATE INDEX IF NOT EXISTS idx_upload_reservations_expires_at ON upload_reservations (expires_at);

CREATE TABLE IF NOT EXISTS chunk_upload_sessions (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  upload_key TEXT NOT NULL,
  total_size BIGINT NOT NULL DEFAULT 0,
  chunk_size BIGINT NOT NULL DEFAULT 0,
  status     TEXT NOT NULL DEFAULT 'open',
  parts_json TEXT NOT NULL DEFAULT '[]',
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL,
  updated_at TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_chunk_upload_sessions_user_key
  ON chunk_upload_sessions (user_id, upload_key) WHERE upload_key <> '';
CREATE INDEX IF NOT EXISTS idx_chunk_upload_sessions_expires_at ON chunk_upload_sessions (expires_at);

CREATE TABLE IF NOT EXISTS user_storage_grants (
  user_id       TEXT PRIMARY KEY,
  granted_bytes BIGINT NOT NULL DEFAULT 0,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS user_storage_states (
  user_id         TEXT PRIMARY KEY,
  used_bytes      BIGINT NOT NULL DEFAULT 0,
  over_limit_since TEXT,
  updated_at      TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS asset_folders (
  id            TEXT PRIMARY KEY,
  owner_user_id TEXT NOT NULL,
  parent_id     TEXT NOT NULL DEFAULT '',
  name          TEXT NOT NULL,
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_asset_folders_owner ON asset_folders (owner_user_id, parent_id);

CREATE TABLE IF NOT EXISTS assets (
  id            TEXT PRIMARY KEY,
  owner_user_id TEXT NOT NULL,
  folder_id     TEXT NOT NULL DEFAULT '',
  name          TEXT NOT NULL DEFAULT '',
  kind          TEXT NOT NULL DEFAULT 'image',
  status        TEXT NOT NULL DEFAULT 'active',
  created_at    TEXT NOT NULL,
  updated_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_assets_owner ON assets (owner_user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS asset_versions (
  id          TEXT PRIMARY KEY,
  asset_id    TEXT NOT NULL,
  version     INTEGER NOT NULL,
  resource_id TEXT NOT NULL,
  created_at  TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_asset_versions_asset_version ON asset_versions (asset_id, version);

CREATE TABLE IF NOT EXISTS asset_representations (
  id               TEXT PRIMARY KEY,
  asset_version_id TEXT NOT NULL,
  kind             TEXT NOT NULL,
  resource_id      TEXT NOT NULL,
  created_at       TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_asset_representations_version
  ON asset_representations (asset_version_id, kind);

