-- Capability: audit. Append-time user snapshot columns (ruling L5, 2026-12-24).
-- These columns freeze who the event was about at append time; the read side
-- never joins another domain's user table to derive them.
--
-- Existing rows stay readable: every new column has an empty-string default, so
-- an old entry simply carries no snapshot. No existing table or row is rewritten.

ALTER TABLE admin_audit_events ADD COLUMN snapshot_username TEXT NOT NULL DEFAULT '';
ALTER TABLE admin_audit_events ADD COLUMN snapshot_display_name TEXT NOT NULL DEFAULT '';
ALTER TABLE admin_audit_events ADD COLUMN snapshot_account TEXT NOT NULL DEFAULT '';
