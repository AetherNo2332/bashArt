-- Capability: task. Explicit billing kind so a non-billing control lease is a
-- first-class task and never a zero-priced paid submission.
--
-- 'order' (default, all existing rows): the task was committed together with
-- the Billing reserve transaction and carries a billing_order_id.
-- 'none': an explicitly unbilled control lease, written only by
-- Store.InsertControlTask after the injected preparer declared the plan
-- unbilled. It has billing_order_id = '' and authorized_charge_microcredits = 0;
-- it never creates, reserves, settles or refunds money.
ALTER TABLE tasks ADD COLUMN billing_kind TEXT NOT NULL DEFAULT 'order';
