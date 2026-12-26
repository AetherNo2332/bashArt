-- 00094_channeladmin: append upstream-cost legs and a cost-known flag to the
-- declarative price tiers of channel_model_price_tiers.
--
-- Ownership: capability/channeladmin. No new table, no cross-domain keys; six
-- columns are appended to the table 00015 created.
--
-- Column semantics:
--   cost_unit_price_microcredits / cost_input_token_price_microcredits /
--   cost_output_token_price_microcredits / cost_cached_token_price_microcredits /
--   cost_cache_write_token_price_microcredits are the upstream cost legs in
--   microcredits. They are the provider-side cost, distinct from the billing
--   price legs above; a cost leg of 0 means "free" only when cost_configured is
--   true.
--   cost_configured marks whether the upstream cost is known for this tier.
--   FALSE means the cost is unknown: the five cost legs must all read 0 and
--   must not be interpreted as "free". TRUE means the five legs are real
--   cost figures (a leg may still be 0 = free).
--
-- Backfill semantics for rows that existed before this migration: every leg
-- takes 0 and cost_configured defaults to FALSE, so pre-existing tiers report
-- unknown cost rather than a fabricated zero cost.
--
-- Portable SQLite + Postgres: plain ALTER TABLE ADD COLUMN, no partial index
-- and no dialect-specific syntax.

ALTER TABLE channel_model_price_tiers ADD COLUMN cost_unit_price_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE channel_model_price_tiers ADD COLUMN cost_input_token_price_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE channel_model_price_tiers ADD COLUMN cost_output_token_price_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE channel_model_price_tiers ADD COLUMN cost_cached_token_price_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE channel_model_price_tiers ADD COLUMN cost_cache_write_token_price_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE channel_model_price_tiers ADD COLUMN cost_configured BOOLEAN NOT NULL DEFAULT FALSE;
