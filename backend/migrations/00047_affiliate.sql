-- Capability: affiliate. Owns the affiliate profile (promoter code and
-- per-promoter rate override), the one-time referral binding of a user to a
-- promoter, and the commission record (one idempotent row per order reference).
-- The credit ledger itself stays in billing (credit_accounts /
-- credit_ledger_entries); affiliate only records the commission row and credits
-- through the billing public contract. No存量: the tables were extracted from
-- 00005_billing.sql and renamed from referral_* without a compatibility layer.

CREATE TABLE IF NOT EXISTS affiliate_profiles (
  user_id        TEXT PRIMARY KEY,
  code           TEXT NOT NULL,
  commission_bps BIGINT NOT NULL DEFAULT 0,
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_affiliate_profiles_code ON affiliate_profiles (code) WHERE code <> '';

CREATE TABLE IF NOT EXISTS affiliate_bindings (
  id                TEXT PRIMARY KEY,
  referrer_user_id  TEXT NOT NULL,
  referred_user_id  TEXT NOT NULL,
  created_at        TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_affiliate_bindings_referred
  ON affiliate_bindings (referred_user_id);
CREATE INDEX IF NOT EXISTS idx_affiliate_bindings_referrer
  ON affiliate_bindings (referrer_user_id, created_at DESC);

CREATE TABLE IF NOT EXISTS affiliate_commissions (
  id                  TEXT PRIMARY KEY,
  referrer_user_id    TEXT NOT NULL,
  referred_user_id    TEXT NOT NULL,
  order_id            TEXT NOT NULL DEFAULT '',
  amount_microcredits BIGINT NOT NULL,
  reference_key       TEXT NOT NULL,
  created_at          TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_affiliate_commissions_reference
  ON affiliate_commissions (reference_key) WHERE reference_key <> '';
