-- 00082_affiliate: write-time snapshot columns on the affiliate commission row.
--
-- Ownership: capability/affiliate. The commission row stays owned by affiliate;
-- the billing ledger remains the only credit account writer. No cross-domain
-- keys are declared.
--
-- Column semantics:
--   order_credits_microcredits  the order credits the commission was computed
--                                from, snapshotted at write time (microcredits).
--                                A zero value means "no order credits carried".
--   rate_bps                    the applied commission basis points,
--                                snapshotted at write time. Zero means the
--                                profile override / policy fallback rate was
--                                not applied (a zero-rate no-op records no row).
--
-- Backfill semantics for rows that existed before this migration: both columns
-- take their default — 0 — which is a neutral snapshot, not a reconstructed
-- fact; old rows keep their original amount_microcredits.
--
-- Portable SQLite + Postgres: plain ALTER TABLE ADD COLUMN, no dialect-specific
-- syntax.

ALTER TABLE affiliate_commissions ADD COLUMN order_credits_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE affiliate_commissions ADD COLUMN rate_bps BIGINT NOT NULL DEFAULT 0;
