-- Capability: assets (W3-A quota accounting).
--
-- A reservation is now tied to the upload identity it was made for. Before
-- this column the row could only be counted, never consumed: once the upload
-- registered its resource the reservation stayed live, so the same bytes were
-- counted twice (used + reserved). The registration transaction now deletes
-- the row of its (user_id, upload_key); the partial unique index keeps at most
-- one live reservation per upload identity, while legacy rows (empty key) are
-- untouched.

ALTER TABLE upload_reservations ADD COLUMN upload_key TEXT NOT NULL DEFAULT '';

CREATE UNIQUE INDEX IF NOT EXISTS idx_upload_reservations_user_upload_key
  ON upload_reservations (user_id, upload_key) WHERE upload_key <> '';
