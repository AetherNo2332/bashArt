-- Capability: payment. Ruling W1-1 D-5 (2026-12-26): reconciliation run
-- per-day mutual exclusion, lease takeover and failure state.
--
-- The run stays unique per business day (the existing idx_..._day unique index
-- is kept; the mutex is not split by provider). provider remains a run-level
-- label. The six new columns carry the claim/lease/failure lifecycle:
--   attempt_count      how many claims the day's single row has absorbed
--   started_at         when the current attempt started
--   lease_expires_at   when the current running lease expires ('' = no lease)
--   finished_at        when the attempt reached done/failed ('' = still running)
--   failure_code       closed vocabulary of the last failed attempt
--   failure_summary    truncated, safe summary of the last failed attempt
--
-- Portable SQLite + Postgres: plain ALTER TABLE ADD COLUMN with NOT NULL
-- defaults, one backfill UPDATE and one plain CREATE INDEX IF NOT EXISTS. No
-- partial index, no dialect-specific function, no new table.
--
-- Backfill: every row written before this migration is a finished run: one
-- attempt, started and finished at the original created_at, no lease and no
-- failure record. The UPDATE matches only the rows the ADD COLUMN default left
-- with an empty started_at; a forward re-run is a no-op (IF NOT EXISTS and the
-- empty-predicate guard). Rollback is a manual reversal of these additive
-- columns and is not part of the forward migration.

ALTER TABLE payment_reconciliation_runs ADD COLUMN attempt_count BIGINT NOT NULL DEFAULT 1;
ALTER TABLE payment_reconciliation_runs ADD COLUMN started_at TEXT NOT NULL DEFAULT '';
ALTER TABLE payment_reconciliation_runs ADD COLUMN lease_expires_at TEXT NOT NULL DEFAULT '';
ALTER TABLE payment_reconciliation_runs ADD COLUMN finished_at TEXT NOT NULL DEFAULT '';
ALTER TABLE payment_reconciliation_runs ADD COLUMN failure_code TEXT NOT NULL DEFAULT '';
ALTER TABLE payment_reconciliation_runs ADD COLUMN failure_summary TEXT NOT NULL DEFAULT '';

UPDATE payment_reconciliation_runs
SET attempt_count = 1,
    started_at = created_at,
    finished_at = created_at,
    lease_expires_at = '',
    failure_code = '',
    failure_summary = ''
WHERE started_at = '';

-- Query support: the administrator list filters by exact status and orders by
-- newest day first, so a (status, day) composite index serves both the filtered
-- count and the paged read without a separate status index.
CREATE INDEX IF NOT EXISTS idx_payment_reconciliation_runs_status_day
  ON payment_reconciliation_runs (status, day);
