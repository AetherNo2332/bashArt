-- 00063_billing: redeem-code disable (batch + single code).
--
-- An unredeemed batch or code can be disabled by an administrator; a disabled
-- code can no longer be claimed. A redeemed code/batch refuses to disable: the
-- conditional update matches only unredeemed rows, and the audit entry rides the
-- same transaction as the flag. disabled_at / disabled_by record the disabling
-- actor and time for the governance read.

ALTER TABLE redeem_batches ADD COLUMN disabled BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE redeem_batches ADD COLUMN disabled_at TEXT NOT NULL DEFAULT '';
ALTER TABLE redeem_batches ADD COLUMN disabled_by TEXT NOT NULL DEFAULT '';

ALTER TABLE redeem_codes ADD COLUMN disabled BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE redeem_codes ADD COLUMN disabled_at TEXT NOT NULL DEFAULT '';
ALTER TABLE redeem_codes ADD COLUMN disabled_by TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS redeem_codes_batch_disabled_idx ON redeem_codes (batch_id, disabled);
