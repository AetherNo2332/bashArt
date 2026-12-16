-- Capability: billing. The payment notification inbox records which provider
-- order a callback referred to. The original notification body is replayed by
-- the maintenance retry job, which needs the provider order id to find the
-- checkout even when the callback carried no event id of its own.
--
-- The existing unique (provider, provider_event_id) index stays the inbox key:
-- a callback without an event id uses its provider order id as that key.

ALTER TABLE payment_notifications ADD COLUMN provider_order_id TEXT NOT NULL DEFAULT '';
