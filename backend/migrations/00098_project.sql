-- Domain: project. Wave 9. Two additive pieces:
--   1. Project head generic subset (C4-8): free-text description and a cover
--      resource id. The cover holds an opaque assets resource id; no external
--      URL column is stored. Drama-specific head facts (style preset, default
--      model, aspect ratio, type, source type) stay out of the generic head.
--   2. Canvas ↔ project binding (C4-1, owner=project): one link row per
--      (project, canvas). A canvas belongs to at most one project this wave;
--      the canvas row carries no project-owned column. No cross-table
--      constraints: ids are opaque values only (domain rule R6).
--
-- Portable SQLite + Postgres: plain ALTER TABLE ADD COLUMN with NOT NULL
-- defaults; existing rows stay readable with empty head facts. No backfill
-- UPDATE. Rollback is a manual reversal of these additive columns and table.

ALTER TABLE project_projects ADD COLUMN description TEXT NOT NULL DEFAULT '';
ALTER TABLE project_projects ADD COLUMN cover_resource_id TEXT NOT NULL DEFAULT '';

CREATE TABLE IF NOT EXISTS project_canvas_links (
  id             TEXT PRIMARY KEY,
  project_id     TEXT NOT NULL,
  owner_user_id  TEXT NOT NULL,
  canvas_id      TEXT NOT NULL,
  created_at     TEXT NOT NULL,
  updated_at     TEXT NOT NULL
);

-- A canvas is bound to at most one project this wave (single binding).
CREATE UNIQUE INDEX IF NOT EXISTS idx_project_canvas_links_canvas
  ON project_canvas_links (canvas_id);

-- The same canvas may not be linked twice into the same project.
CREATE UNIQUE INDEX IF NOT EXISTS idx_project_canvas_links_project_canvas
  ON project_canvas_links (project_id, canvas_id);

-- Project detail lists its canvases in creation order.
CREATE INDEX IF NOT EXISTS idx_project_canvas_links_project_created
  ON project_canvas_links (project_id, created_at, id);

-- Owner-scoped reverse lookup / unbind / occupancy probe.
CREATE INDEX IF NOT EXISTS idx_project_canvas_links_owner_canvas
  ON project_canvas_links (owner_user_id, canvas_id);
