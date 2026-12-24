-- Capability: payment. Ruling W1-payment (2026-12-24): order-line product-name
-- snapshot, reconciliation run provider dimension, storage product duration mode.
--
-- Existing rows stay readable: every new column has a default, so an old order
-- carries an empty product name, an old run an empty provider and an old product
-- the legacy "days" duration mode. No existing table or row is rewritten.

-- P2: the product name is copied onto the order line at checkout; the read side
-- never joins the catalogue to recover a name that later changed.
ALTER TABLE payment_orders ADD COLUMN product_name TEXT NOT NULL DEFAULT '';

-- P4: the reconciliation run header records which provider the run compared.
ALTER TABLE payment_reconciliation_runs ADD COLUMN provider TEXT NOT NULL DEFAULT '';

-- P7: storage entitlement duration mode. "days" keeps the legacy shape: positive
-- bytes and positive days; "permanent" grants bytes with no expiry days.
ALTER TABLE topup_products ADD COLUMN duration_mode TEXT NOT NULL DEFAULT 'days';
