-- Capability: billing. Record the exact signed movement of every ledger row
-- and an explicit per-user sequence that orders the ledger.
-- (The file suffix is the owning package, "billing", as G6 requires; this is a
-- second additive billing migration after 00006_billing.sql.)
--
-- 00005_billing.sql stored amount_microcredits plus the post-movement
-- snapshots only. For order_settle the movement depends on the order state at
-- write time: a token settlement releases min(A, R) of the hold and charges
-- max(A - R, 0) from available, while a restore charges the recomputed actual
-- directly from available because the whole refund already returned the hold.
-- The split therefore cannot be derived from entry_type + amount, and
-- reconstructing it from a page's snapshots stopped working once a row sat on
-- the page boundary.
--
-- Every ledger row now stores the signed (available, reserved) deltas that were
-- applied to the account with it. The wallet's VerifyChain compares the stored
-- chain against these deltas instead of guessing a settlement split.
--
-- entry_seq is the explicit order of one user's ledger. created_at is
-- variable-width RFC3339Nano TEXT (".12Z" sorts after ".123Z" as a string) and
-- production UUIDv7 ids are random within one millisecond, so neither can order
-- two rows written in the same transaction (a settle plus its settle-refund
-- share one created_at). The store allocates entry_seq = MAX(entry_seq)+1 per
-- user inside the same transaction that locks the account row, and Entries
-- pages by entry_seq DESC, created_at DESC, id DESC.
--
-- No backfill: Slice 1 is greenfield and the migration is applied before any
-- new ledger movement is written. Rows written before this migration keep
-- entry_seq 0 and the 0/0 delta defaults; a pre-existing row with a non-zero
-- amount is not part of a valid chain under the stored-delta rule.

ALTER TABLE credit_ledger_entries ADD COLUMN available_delta_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE credit_ledger_entries ADD COLUMN reserved_delta_microcredits BIGINT NOT NULL DEFAULT 0;
ALTER TABLE credit_ledger_entries ADD COLUMN entry_seq BIGINT NOT NULL DEFAULT 0;

CREATE INDEX IF NOT EXISTS idx_credit_ledger_entries_user_seq
  ON credit_ledger_entries (user_id, entry_seq DESC);
