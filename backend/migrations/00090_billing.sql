-- 00090_billing: persisted model/route facts on billing orders.
--
-- The frozen model and channel routing facts are persisted on the order so the
-- administrator order list can project the model code/name without re-running
-- routing. These columns store key/id only, never a display name:
-- model_key is the provider/model key; logical_model_id, channel_id and
-- channel_model_id are the frozen routing ids. The catalog code/name itself is
-- resolved on read from the model directory and is not stored here.
-- A missing fact (legacy row or caller that did not supply it) reads back as the
-- empty string default; an empty fact is never treated as a model lookup.

ALTER TABLE billing_orders ADD COLUMN model_key TEXT NOT NULL DEFAULT '';
ALTER TABLE billing_orders ADD COLUMN logical_model_id TEXT NOT NULL DEFAULT '';
ALTER TABLE billing_orders ADD COLUMN channel_id TEXT NOT NULL DEFAULT '';
ALTER TABLE billing_orders ADD COLUMN channel_model_id TEXT NOT NULL DEFAULT '';

-- Quantity is the persisted billable usage count (image count for a fixed
-- image order). 0 means not provided / unknown: a legacy row or a caller that
-- did not supply the fact reads back 0, and a missing fact must never be
-- filled with a default 1. Per_second bills from actual_duration_ms and token
-- from the token lines, so this column is not their usage fact.
ALTER TABLE billing_orders ADD COLUMN quantity BIGINT NOT NULL DEFAULT 0;
