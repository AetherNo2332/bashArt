-- Capability: payment. Ruling W5-S2-01 (2026-12-27): administrator order
-- reversal lifecycle paid -> refunding -> refunded.
--
-- The three additive columns carry the terminal refund facts. refunding stays a
-- value of the existing status column; no new status column and no refund
-- idempotency key column is added. Existing rows stay readable: every new
-- column has a NOT NULL default, so an order written before this migration
-- carries an empty refunded_at, refunded_by and refund_reason. No existing
-- table or row is rewritten.
--
-- Portable SQLite + Postgres: plain ALTER TABLE ADD COLUMN with NOT NULL
-- defaults. No backfill UPDATE: a non-refunded order must keep the empty
-- terminal facts. Rollback is a manual reversal of these additive columns and
-- is not part of the forward migration.

ALTER TABLE payment_orders ADD COLUMN refunded_at TEXT NOT NULL DEFAULT '';
ALTER TABLE payment_orders ADD COLUMN refunded_by TEXT NOT NULL DEFAULT '';
ALTER TABLE payment_orders ADD COLUMN refund_reason TEXT NOT NULL DEFAULT '';
