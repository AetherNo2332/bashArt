-- 00087_affiliate: the signup / daily check-in bonus grant records.
--
-- Ownership: capability/affiliate. The billing ledger remains the only credit
-- account writer; this table records which affiliate bonus grant has already
-- landed so the user-side status and the signup hook stay replay-safe. No
-- cross-domain foreign keys are declared.
--
-- Column semantics:
--   grant_type    "signup" (one-time registration bonus) or "checkin"
--                 (one daily check-in bonus).
--   grant_day     the UTC business day (YYYY-MM-DD) the grant applies to.
--                 The signup record stamps the registration day; the check-in
--                 record stamps the check-in day.
--   reference_key the billing ledger idempotency key: "signup:<user_id>" or
--                 "checkin:<user_id>:<YYYY-MM-DD>".
--   amount_microcredits the granted bonus amount (microcredits) mirrored from
--                 the ledger credit for local status reads.
--
-- Uniqueness:
--   reference_key (partial, non-empty) makes a replay idempotent on the ledger
--   key; (user_id, grant_type, grant_day) makes one check-in per day and one
--   signup grant per user the single source.
--
-- Portable SQLite + Postgres: plain table definition with partial / composite
-- unique indexes, no dialect-specific syntax.

CREATE TABLE IF NOT EXISTS affiliate_bonus_grants (
  id                  TEXT PRIMARY KEY,
  user_id             TEXT NOT NULL,
  grant_type          TEXT NOT NULL,
  grant_day           TEXT NOT NULL,
  reference_key       TEXT NOT NULL,
  amount_microcredits BIGINT NOT NULL,
  created_at          TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_affiliate_bonus_grants_reference
  ON affiliate_bonus_grants (reference_key) WHERE reference_key <> '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_affiliate_bonus_grants_user_type_day
  ON affiliate_bonus_grants (user_id, grant_type, grant_day);
