-- 00093_billing: actual delivered quantity on billing orders (D6/D3).
--
-- actual_quantity is the billable quantity reported at settlement (e.g. the
-- delivered image count for a fixed image order). It is a settle-side fact:
-- 0 means not provided / unknown, and a missing fact must never be filled with
-- a default 1. It only feeds the fixed image cost recomputation (unit price ×
-- actual quantity, falling back to the reserve-time Quantity when the actual
-- fact is absent); it does not rewrite the reserve-frozen Quantity,
-- ReservedMicrocredits, any sale price or the recorded actual charge. A
-- legacy row or a caller that did not supply the fact reads back 0.

ALTER TABLE billing_orders ADD COLUMN actual_quantity BIGINT NOT NULL DEFAULT 0;
