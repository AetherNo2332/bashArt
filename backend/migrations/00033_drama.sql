-- Domain: drama. Owns import/export package records and the downloadable
-- artifacts registered for a package. Archive size is bounded to 8 GiB and a
-- cover to 20 MiB in the domain; the real archive executor is injected.

CREATE TABLE IF NOT EXISTS drama_packages (
  id             TEXT PRIMARY KEY,
  work_id        TEXT NOT NULL,
  owner_user_id  TEXT NOT NULL,
  direction      TEXT NOT NULL,
  state          TEXT NOT NULL DEFAULT 'pending',
  manifest_json  TEXT NOT NULL DEFAULT '{}',
  zip_bytes      BIGINT NOT NULL DEFAULT 0,
  cover_bytes    BIGINT NOT NULL DEFAULT 0,
  error_text     TEXT NOT NULL DEFAULT '',
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL,
  finished_at    TEXT NOT NULL DEFAULT ''
);
CREATE INDEX IF NOT EXISTS idx_drama_packages_work ON drama_packages (work_id, created_at);

CREATE TABLE IF NOT EXISTS drama_export_artifacts (
  id           TEXT PRIMARY KEY,
  work_id      TEXT NOT NULL,
  package_id   TEXT NOT NULL,
  episode_id   TEXT NOT NULL DEFAULT '',
  cut_id       TEXT NOT NULL DEFAULT '',
  asset_id     TEXT NOT NULL,
  asset_version INTEGER NOT NULL,
  resource_id  TEXT NOT NULL,
  size_bytes   BIGINT NOT NULL DEFAULT 0,
  created_at   TEXT NOT NULL
);
CREATE INDEX IF NOT EXISTS idx_drama_export_artifacts_package ON drama_export_artifacts (package_id);
