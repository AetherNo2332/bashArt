-- 00079_payment: channel configuration management plane tables.
--
-- Ownership: capability/payment. Both tables are owned by the payment domain;
-- no cross-domain keys are declared (channel ids are opaque manifest ids,
-- actor ids are opaque account ids validated by the calling capability).
--
-- Migration semantics:
--   * payment_channel_configs is an append-only version ledger. Each save
--     writes a new (channel_id, version) row; older versions are never updated
--     so a callback pinned to a config version can still resolve it.
--   * config_cipher is JSON of field-name -> value, where secret values are
--     credential.Seal tokens (enc:v1: prefix) bound to channel.field. The
--     service never stores a plaintext secret in this column.
--   * config_digest is the digest of the canonical plaintext JSON, so a
--     version can be verified without opening any token.
--   * payment_settings is a singleton keyed by a fixed 'default' row.
--
-- Portable SQLite + Postgres: plain DDL with IF NOT EXISTS guards and plain
-- CREATE INDEX IF NOT EXISTS; no partial index and no dialect-specific syntax.

CREATE TABLE IF NOT EXISTS payment_channel_configs (
  id                  TEXT PRIMARY KEY,
  channel_id          TEXT NOT NULL,
  version             INTEGER NOT NULL,
  enabled             INTEGER NOT NULL DEFAULT 0,
  close_after_minutes INTEGER NOT NULL DEFAULT 0,
  config_cipher       TEXT NOT NULL DEFAULT '',
  config_digest       TEXT NOT NULL DEFAULT '',
  updated_at          TEXT NOT NULL,
  updated_by          TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_payment_channel_configs_version
  ON payment_channel_configs (channel_id, version);

CREATE TABLE IF NOT EXISTS payment_settings (
  id                   TEXT PRIMARY KEY,
  default_currency     TEXT NOT NULL DEFAULT 'CNY',
  usd_cny_rate_micros  BIGINT NOT NULL DEFAULT 0,
  updated_at           TEXT NOT NULL,
  updated_by           TEXT NOT NULL DEFAULT ''
);
