-- 00072_billing: redeem-code secret hardening (D-BILL-02) and batch expiry
-- (D-BILL-01).
--
-- D-BILL-02: redeem_codes.code stored the plaintext bearer secret and the
-- unique lookup index was on that plaintext. This migration removes the
-- plaintext column entirely and keeps only:
--   code_hash   - SHA-256 of the normalised 32-hex-character code, computed
--                 with foundation/id.HashHex (length-prefixed, domain
--                 "billing.redeem_code"); it is the only lookup key.
--   code_suffix - the last 6 characters, for display in the administrator
--                 detail list only.
-- The 32-character code is the 128-bit value of a UUIDv7 (48-bit timestamp +
-- 74 random bits; version/variant bits are fixed), so guessing one specific
-- code costs about 2^74 random trials. An unsalted SHA-256 is the right hash
-- for a high-entropy random secret: offline brute force is infeasible, there
-- is no low-entropy password to stretch, and billing has no pepper/key
-- management to rotate. The partial unique index moves from code to
-- code_hash; code stays the single identity for claim, disable and duplicate
-- detection.
--
-- There is no backfill. This is a greenfield schema (no cutover, no existing
-- data). A row written before this migration keeps code_hash = '' and can
-- therefore never match a claim (fail closed); dropping the plaintext column
-- is intentional. The row's old plaintext is not retained anywhere.
--
-- D-BILL-01: redeem_batches.expires_at is an optional UTC RFC3339 timestamp;
-- NULL means the batch never expires. A claim must satisfy
-- expires_at > now in the same conditional update that marks the code
-- redeemed, so an expired batch can never be claimed (not even concurrently).
-- Expiry is batch-level only: one batch is minted for one campaign with one
-- validity window, per-code revocation already exists as the disable axis, and
-- the create contract has no per-code expiry input. The redeem_codes
-- projection joins its batch's expires_at so the single-code list shows the
-- effective expiry without storing a second copy.

DROP INDEX IF EXISTS idx_redeem_codes_code;

ALTER TABLE redeem_codes ADD COLUMN code_hash TEXT NOT NULL DEFAULT '';
ALTER TABLE redeem_codes ADD COLUMN code_suffix TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_redeem_codes_code_hash
  ON redeem_codes (code_hash) WHERE code_hash <> '';

ALTER TABLE redeem_codes DROP COLUMN code;

ALTER TABLE redeem_batches ADD COLUMN expires_at TEXT;
