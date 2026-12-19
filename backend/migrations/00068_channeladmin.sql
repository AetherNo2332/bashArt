-- Capability: channeladmin. Add a persistent monotonic revision to system
-- channels and channel models so the admin write axis can return a real
-- version number instead of a hard-coded zero. Existing rows backfill to 1;
-- every create / update / enable-toggle / concurrency change / model save /
-- upsert / reorder increments the affected row's revision. This is an
-- additive column change: no table ownership is reassigned.

ALTER TABLE model_channels ADD COLUMN revision INTEGER NOT NULL DEFAULT 1;
ALTER TABLE channel_models ADD COLUMN revision INTEGER NOT NULL DEFAULT 1;
