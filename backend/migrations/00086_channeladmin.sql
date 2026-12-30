-- Capability: channeladmin. Ruling B6/B7 (2026-12-24): link an upstream call
-- log to its billing order by id on the read side. Amounts, costs, prices and
-- order names are deliberately NOT copied onto the log row: the admin read axis
-- projects them on demand from the billing order through the injected narrow
-- port. The column is additive TEXT with an empty default so existing rows
-- backfill an empty order id; no existing table or row is rewritten.

ALTER TABLE api_call_logs ADD COLUMN billing_order_id TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_api_call_logs_billing_order ON api_call_logs (billing_order_id);
