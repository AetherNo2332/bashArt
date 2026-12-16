-- Domain: project. Owns the project asset catalog organization: folder tree and
-- project-to-asset-version links. Asset rows, versions, resources and their
-- storage stay in capability/assets; these tables only hold the project's own
-- organization facts and the opaque ids returned by the assets catalog.

CREATE TABLE IF NOT EXISTS project_folders (
  id             TEXT PRIMARY KEY,
  project_id     TEXT NOT NULL,
  owner_user_id  TEXT NOT NULL,
  parent_id      TEXT NOT NULL DEFAULT '',
  name           TEXT NOT NULL,
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_project_folders_project_parent
  ON project_folders (project_id, parent_id);

CREATE UNIQUE INDEX IF NOT EXISTS idx_project_folders_sibling_name
  ON project_folders (project_id, parent_id, name);

CREATE TABLE IF NOT EXISTS project_asset_links (
  id                TEXT PRIMARY KEY,
  project_id        TEXT NOT NULL,
  owner_user_id     TEXT NOT NULL,
  folder_id         TEXT NOT NULL DEFAULT '',
  asset_id          TEXT NOT NULL,
  asset_version_id  TEXT NOT NULL,
  version           INTEGER NOT NULL,
  resource_id       TEXT NOT NULL,
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_project_asset_links_project_created
  ON project_asset_links (project_id, created_at, id);

CREATE INDEX IF NOT EXISTS idx_project_asset_links_folder
  ON project_asset_links (project_id, folder_id);

-- One project links a given asset version at most once.
CREATE UNIQUE INDEX IF NOT EXISTS idx_project_asset_links_version
  ON project_asset_links (project_id, asset_id, asset_version_id);
