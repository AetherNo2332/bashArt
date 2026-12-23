-- 00077_assets: append-only version rows for the user's own OSS configuration.
--
-- Ownership: capability/assets. user_id / location_id are opaque indexed values
-- that the owning side validates through its own invariants; no cross-domain
-- keys are declared.
--
-- Append-only version semantics:
--   * Saving a user OSS configuration inserts a new row; existing rows are never
--     updated or deleted. The previous row remains the historical record that
--     resources bound to that version still resolve against. Revoking, disabling
--     or rebinding a user does not rewrite or remove an older row.
--   * version counts the saved revisions within one user (1, 2, 3, ...); when
--     two rows share the same version, created_at (RFC3339 UTC text) orders
--     them. The active configuration is the latest row for the user.
--   * location_id points at a scope='user' storage_locations snapshot row. The
--     snapshot carries the non-sensitive placement facts (provider, endpoint,
--     bucket, path prefix, CDN, ...); binding it keeps the historical placement
--     stable even after the current configuration changes.
--   * credentials_enc holds only the foundation/credential enc:v1: ciphertext of
--     the access credentials. This migration stores it verbatim: it does not
--     parse, decrypt or persist any plaintext secret. An empty string means no
--     credential is stored for the row.
--   * provider is the object-storage vendor the user selected. local is a
--     platform-side placement, not a user choice, and is absent from the CHECK.
--   * Platform-wide switches such as the allow-user-S3 gate belong to
--     policysettings, not this table; they are not duplicated here.
--
-- Portable SQLite + Postgres: plain DDL with IF NOT EXISTS guards and a plain
-- CREATE INDEX IF NOT EXISTS; no partial index and no dialect-specific syntax.

CREATE TABLE IF NOT EXISTS user_oss_settings (
  id             TEXT PRIMARY KEY,
  user_id        TEXT NOT NULL,
  version        INTEGER NOT NULL CHECK (version > 0),
  provider       TEXT NOT NULL CHECK (provider IN ('aliyun', 'tencent', 'qiniu', 'volcengine', 's3')),
  enabled        INTEGER NOT NULL DEFAULT 0 CHECK (enabled IN (0, 1)),
  location_id    TEXT NOT NULL DEFAULT '',
  credentials_enc TEXT NOT NULL DEFAULT '',
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_user_oss_settings_user_created
  ON user_oss_settings (user_id, created_at DESC);
