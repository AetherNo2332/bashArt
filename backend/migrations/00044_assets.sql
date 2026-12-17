-- Capability: assets. Durable cross-domain asset reference ledger and the
-- atomic delete seal.
--
-- A consumer acquires one ledger row per binding (owner_user_id + ref_id) for
-- one resource before it commits the binding. Acquire verifies the resource
-- exists for the owner and is not sealed for deletion; Release removes only
-- that ref_id row and never the resource. DeleteResources seals a resource in
-- one transaction after re-checking the ledger and the catalog, so a concurrent
-- acquire and delete can never both succeed.
CREATE TABLE IF NOT EXISTS asset_references (
  ref_id        TEXT NOT NULL,
  owner_user_id TEXT NOT NULL,
  resource_id   TEXT NOT NULL,
  kind          TEXT NOT NULL DEFAULT '',
  asset_id      TEXT NOT NULL DEFAULT '',
  version_id    TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL,
  PRIMARY KEY (owner_user_id, ref_id)
);

CREATE INDEX IF NOT EXISTS idx_asset_references_resource
  ON asset_references (resource_id);

ALTER TABLE resources ADD COLUMN delete_sealed_at TEXT NOT NULL DEFAULT '';
