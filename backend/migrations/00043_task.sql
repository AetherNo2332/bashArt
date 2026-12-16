-- Capability: task. Durable terminal-result delivery state on the task row.
--
-- A terminal write enqueues the result in the same transaction. A dispatcher
-- claims a due pending delivery with a lease, calls the registered consumer
-- sink, then marks it delivered or records an attempt with backoff. The row is
-- the single outbox fact, so a crash between the terminal task write and the
-- consumer callback is recoverable by listing due rows again.
ALTER TABLE tasks ADD COLUMN delivery_state TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN delivery_attempts INTEGER NOT NULL DEFAULT 0;
ALTER TABLE tasks ADD COLUMN delivery_next_attempt_at TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN delivery_lease_owner TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN delivery_lease_expires_at TEXT;
ALTER TABLE tasks ADD COLUMN delivery_last_error TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN delivered_at TEXT NOT NULL DEFAULT '';
