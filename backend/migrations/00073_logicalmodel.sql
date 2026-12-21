-- 00073_logicalmodel: model_defaults table for the defaultmodels subpackage.
--
-- Stores the system/user default pointer to a logical model. The row holds
-- only the stable logical model id; no display string, channel key or
-- snapshot is stored. The key is the (scope_kind, scope_id, capability)
-- triple; scope_id is the empty string for a system row and the user id
-- for a user row. revision is the optimistic-concurrency counter written
-- by the store CAS.
--
-- This is a greenfield schema: no backfill and no legacy compatibility.
-- No cross-domain keys are declared; model_id is an indexed value that the
-- defaultmodels invariant validates against the logical model catalog.
CREATE TABLE IF NOT EXISTS model_defaults (
    scope_kind TEXT NOT NULL,
    scope_id TEXT NOT NULL,
    capability TEXT NOT NULL,
    model_id TEXT NOT NULL,
    revision INTEGER NOT NULL,
    updated_by TEXT NOT NULL,
    created_at TEXT NOT NULL,
    updated_at TEXT NOT NULL,
    PRIMARY KEY (scope_kind, scope_id, capability)
);

CREATE INDEX IF NOT EXISTS idx_model_defaults_capability
  ON model_defaults (capability, scope_kind);

CREATE INDEX IF NOT EXISTS idx_model_defaults_model_id
  ON model_defaults (model_id);
