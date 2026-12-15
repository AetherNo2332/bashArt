-- Capability: billing. Payment evidence, notification retry
-- state and the D10 product entitlement fields.
--
-- payment_orders gains the paid-callback evidence: the provider-side trade
-- number, the amount actually collected and the persisted checkout URL (the
-- DTO already carried PayURL but the schema had nowhere to keep it). The
-- partial unique index makes one provider trade number usable by at most one
-- order, while rows that never carried a trade number stay outside the index.
--
-- payment_notifications already existed as a verified callback inbox; the
-- retry contract (15s interval, at most 20 attempts) needs the durable counter,
-- the next due time and the last error on that row.
--
-- topup_products keeps the storage entitlement and per-user purchase cap from
-- the legacy product model: kind ('credits' for existing rows), storage_bytes,
-- storage_days and per_user_limit. No existing row is rewritten: the defaults
-- are the credits-only, no-extra-limit shape.

ALTER TABLE payment_orders ADD COLUMN trade_no TEXT NOT NULL DEFAULT '';
ALTER TABLE payment_orders ADD COLUMN paid_cents BIGINT NOT NULL DEFAULT 0;
ALTER TABLE payment_orders ADD COLUMN pay_url TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_payment_orders_provider_trade_no
  ON payment_orders (provider, trade_no) WHERE trade_no <> '';

ALTER TABLE payment_notifications ADD COLUMN attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE payment_notifications ADD COLUMN next_attempt_at TEXT NOT NULL DEFAULT '';
ALTER TABLE payment_notifications ADD COLUMN last_error TEXT NOT NULL DEFAULT '';

ALTER TABLE topup_products ADD COLUMN kind TEXT NOT NULL DEFAULT 'credits';
ALTER TABLE topup_products ADD COLUMN storage_bytes BIGINT NOT NULL DEFAULT 0;
ALTER TABLE topup_products ADD COLUMN storage_days BIGINT NOT NULL DEFAULT 0;
ALTER TABLE topup_products ADD COLUMN per_user_limit BIGINT NOT NULL DEFAULT 0;
