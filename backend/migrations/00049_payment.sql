-- Capability: payment. Add the paid_at / credited_at audit timestamps to
-- payment_orders (decision 1B of payment-admin-wiring-2026-12-18): the admin
-- read axis filters by time_field=created|paid|credited and PaidOn keys the
-- reconciliation business day on paid_at. Existing rows carry an empty string
-- and fall back to updated_at.

ALTER TABLE payment_orders ADD COLUMN paid_at TEXT NOT NULL DEFAULT '';
ALTER TABLE payment_orders ADD COLUMN credited_at TEXT NOT NULL DEFAULT '';