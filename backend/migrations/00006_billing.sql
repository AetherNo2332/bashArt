-- Capability: billing. Records measured usage and the effective price snapshot
-- on billing_orders so a settlement can be computed and replayed from the
-- order row alone.
--
-- 00005_billing.sql already owns price_tier_id, price_tier_version, user_group,
-- price_currency, currency_rate_microcredits, video_formula_tokens,
-- reference_video_duration_ms and reference_video_pixels. Only the columns
-- that are actually missing are added here; none of the 00005 columns is
-- repeated.
--
-- usage_available defaults to FALSE on purpose: rows written before this
-- migration have unknown usage and must fail closed at settlement rather than
-- settle at zero. It is NOT backfilled. New orders are inserted with
-- usage_available=TRUE and a zero-value usage snapshot they replace at settle.

ALTER TABLE billing_orders ADD COLUMN billing_mode TEXT NOT NULL DEFAULT 'token';
ALTER TABLE billing_orders ADD COLUMN usage_available BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE billing_orders ADD COLUMN input_tokens BIGINT NOT NULL DEFAULT 0;
ALTER TABLE billing_orders ADD COLUMN output_tokens BIGINT NOT NULL DEFAULT 0;
ALTER TABLE billing_orders ADD COLUMN cached_tokens BIGINT NOT NULL DEFAULT 0;
ALTER TABLE billing_orders ADD COLUMN cache_write_tokens BIGINT NOT NULL DEFAULT 0;
ALTER TABLE billing_orders ADD COLUMN actual_duration_ms BIGINT NOT NULL DEFAULT 0;
ALTER TABLE billing_orders ADD COLUMN refund_idempotency_key TEXT NOT NULL DEFAULT '';
ALTER TABLE billing_orders ADD COLUMN input_token_price_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE billing_orders ADD COLUMN output_token_price_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE billing_orders ADD COLUMN cached_token_price_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE billing_orders ADD COLUMN cache_write_token_price_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE billing_orders ADD COLUMN unit_price_microcredits BIGINT NOT NULL DEFAULT 0;
