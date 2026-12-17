-- Capability: task. Terminal incident evidence for billing's refund rule.
--
-- TaskFactForOrder previously reported only the terminal status and whether
-- media was restored. Billing's Recoverable rule also excludes a task whose
-- provider call actually succeeded (the failure happened afterwards, for
-- example while storing the result) and a task whose result could not be
-- persisted. Both facts belong to the task row that observed the provider
-- outcome, so the terminal write records them here.
--
-- A succeeded terminal write sets provider_succeeded = TRUE. A failed or
-- canceled write carries the evidence supplied by the worker (Completion).
-- Defaults are FALSE: absent evidence never claims the provider succeeded.
ALTER TABLE tasks ADD COLUMN provider_succeeded BOOLEAN NOT NULL DEFAULT FALSE;
ALTER TABLE tasks ADD COLUMN result_persist_failed BOOLEAN NOT NULL DEFAULT FALSE;
