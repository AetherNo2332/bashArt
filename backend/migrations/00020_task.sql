-- Capability: task. Durable owner-cancellation facts for one task row.
--
-- A cancellation request is a fact, not a second task state: the task's status
-- stays 'running' while its lease is live, and the owning worker observes
-- cancel_requested_at through its next fenced lease renewal. Queued tasks (and
-- running tasks whose lease already expired) become terminal 'canceled' in the
-- same conditional write that bumps control_epoch and clears the lease.
--
-- provider_cancel_status (already created by 00018_task.sql) carries the
-- upstream evidence. It stays '' when no provider acceptance existed,
-- 'requested' when a provider-accepted task was asked to cancel, and is never
-- turned into a refund decision here: billing owns the single refund path.
ALTER TABLE tasks ADD COLUMN cancel_requested_at TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN cancel_reason TEXT NOT NULL DEFAULT '';
ALTER TABLE tasks ADD COLUMN cancel_requested_by TEXT NOT NULL DEFAULT '';
