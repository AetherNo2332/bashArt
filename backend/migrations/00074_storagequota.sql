-- 00074_storagequota: user storage quota capability schema.
--
-- Ownership: capability/storagequota. The grant ledger, the usage state and the
-- upload reservation rows are owned here; there are no cross-domain keys
-- declared. user_id / payment_order_id / revoked_by / created_by are opaque
-- indexed values that the owning side validates through its own invariants.
--
-- This is a greenfield schema: the project has never shipped, so the tables are
-- created at their final shape directly. No legacy one-row-per-user quota row
-- is copied, and no staging table or rename flow is kept.
--
-- user_storage_grants: one row is one issued quota grant. Effective account
-- quota = base quota + bytes of active rows (revoked_at IS NULL, expires_at
-- IS NULL or in the future).
--   source          payment | admin (CHECK)
--   payment_order_id / product_id / product_name  order and product snapshot
--   bytes           granted quota, must be > 0 (CHECK)
--   duration_days   validity window in days (0 = no explicit window)
--   starts_at       grant effective-from timestamp (RFC3339 UTC text)
--   expires_at      NULL = permanent
--   revoked_at       NULL = active; set on revocation
--   revoked_by / revoke_reason  revocation audit fields
--   reference_key   unique idempotency key; NULL is allowed for admin manual
--                   grants; both SQLite and Postgres permit multiple NULLs in a
--                   unique index.
--   note / created_by  free-form note and issuer
--   created_at      issuance timestamp
--
-- user_storage_states: per-user usage counter and over-limit grace marker.
--   user_id          PK
--   used_bytes       platform-side ready resource bytes counted against quota
--   over_limit_since NULL = within quota; RFC3339 UTC text once over limit
--   updated_at       last write timestamp
--
-- upload_reservations: bytes promised by an in-flight upload but not yet
-- registered as a resource.
--   id         PK
--   user_id    owning user
--   size       reserved bytes
--   day        accounting day key
--   upload_key upload identity the reservation is tied to; '' = legacy row
--   expires_at reservation expiry timestamp
--   created_at issuance timestamp

CREATE TABLE IF NOT EXISTS user_storage_grants (
  id               TEXT PRIMARY KEY,
  user_id          TEXT NOT NULL,
  source           TEXT NOT NULL CHECK (source IN ('payment', 'admin')),
  payment_order_id TEXT NOT NULL DEFAULT '',
  product_id       TEXT NOT NULL DEFAULT '',
  product_name     TEXT NOT NULL DEFAULT '',
  bytes            BIGINT NOT NULL CHECK (bytes > 0),
  duration_days    INTEGER NOT NULL DEFAULT 0,
  starts_at        TEXT NOT NULL,
  expires_at       TEXT,
  revoked_at       TEXT,
  revoked_by       TEXT NOT NULL DEFAULT '',
  revoke_reason    TEXT NOT NULL DEFAULT '',
  reference_key    TEXT,
  note             TEXT NOT NULL DEFAULT '',
  created_by       TEXT NOT NULL DEFAULT '',
  created_at       TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_user_storage_grants_user_expires
  ON user_storage_grants (user_id, expires_at);

CREATE UNIQUE INDEX IF NOT EXISTS idx_user_storage_grants_reference_key
  ON user_storage_grants (reference_key) WHERE reference_key <> '';

CREATE TABLE IF NOT EXISTS user_storage_states (
  user_id          TEXT PRIMARY KEY,
  used_bytes       BIGINT NOT NULL DEFAULT 0,
  over_limit_since TEXT,
  updated_at       TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS upload_reservations (
  id         TEXT PRIMARY KEY,
  user_id    TEXT NOT NULL,
  size       BIGINT NOT NULL,
  day        TEXT NOT NULL,
  upload_key TEXT NOT NULL DEFAULT '',
  expires_at TEXT NOT NULL,
  created_at TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_upload_reservations_user_day ON upload_reservations (user_id, day);
CREATE INDEX IF NOT EXISTS idx_upload_reservations_expires_at ON upload_reservations (expires_at);

CREATE UNIQUE INDEX IF NOT EXISTS idx_upload_reservations_user_upload_key
  ON upload_reservations (user_id, upload_key) WHERE upload_key <> '';
