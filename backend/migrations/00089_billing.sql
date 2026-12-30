-- 00089_billing: order cost snapshot (O2/O4/B6).
--
-- The upstream cost prices are frozen on the order at reserve, next to the
-- sale snapshot. Settlement, refund and restore never rewrite these columns:
-- the cost/profit projection reads the frozen snapshot rather than re-reading
-- the current channel price. A NULL amount means that cost line is unknown
-- (not configured): it must never be read as a free zero cost (B8 zero-value
-- semantics). cost_currency is an explicit currency string; empty means the
-- cost currency is unknown.

ALTER TABLE billing_orders ADD COLUMN cost_input_token_price_microcredits BIGINT NULL;
ALTER TABLE billing_orders ADD COLUMN cost_output_token_price_microcredits BIGINT NULL;
ALTER TABLE billing_orders ADD COLUMN cost_cached_token_price_microcredits BIGINT NULL;
ALTER TABLE billing_orders ADD COLUMN cost_cache_write_token_price_microcredits BIGINT NULL;
ALTER TABLE billing_orders ADD COLUMN cost_unit_price_microcredits BIGINT NULL;
ALTER TABLE billing_orders ADD COLUMN cost_currency TEXT NOT NULL DEFAULT '';
ALTER TABLE billing_orders ADD COLUMN cost_currency_rate_microcredits BIGINT NULL;
