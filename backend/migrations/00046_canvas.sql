-- Canvas domain schema. Owner scope is the first dimension of every composite
-- key: the same canvas id under two owners is two independent canvases. There
-- are deliberately no cross-table constraints; ownership and isolation are
-- enforced by the composite key in every statement (domain rule R6).

CREATE TABLE IF NOT EXISTS canvas_canvases (
  owner_scope TEXT    NOT NULL,
  canvas_id   TEXT    NOT NULL,
  revision    BIGINT  NOT NULL,
  title       TEXT    NOT NULL DEFAULT '',
  created_at  TEXT    NOT NULL DEFAULT '',
  updated_at  TEXT    NOT NULL DEFAULT '',
  deleted_at  TEXT    NOT NULL DEFAULT '',
  PRIMARY KEY (owner_scope, canvas_id)
);

-- Canvas library lists only one owner's live canvases in updated order.
CREATE INDEX IF NOT EXISTS idx_canvas_canvases_owner_active
  ON canvas_canvases (owner_scope, deleted_at, updated_at);

CREATE TABLE IF NOT EXISTS canvas_nodes (
  owner_scope TEXT    NOT NULL,
  canvas_id   TEXT    NOT NULL,
  node_id     TEXT    NOT NULL,
  node_type   TEXT    NOT NULL,
  version     BIGINT  NOT NULL,
  deleted     INTEGER NOT NULL DEFAULT 0,
  PRIMARY KEY (owner_scope, canvas_id, node_id)
);

CREATE TABLE IF NOT EXISTS canvas_fields (
  owner_scope TEXT    NOT NULL,
  canvas_id   TEXT    NOT NULL,
  node_id     TEXT    NOT NULL,
  path        TEXT    NOT NULL,
  value_json  TEXT    NOT NULL,
  version     BIGINT  NOT NULL,
  PRIMARY KEY (owner_scope, canvas_id, node_id, path)
);

CREATE TABLE IF NOT EXISTS canvas_commands (
  owner_scope  TEXT   NOT NULL,
  canvas_id    TEXT   NOT NULL,
  op_id        TEXT   NOT NULL,
  revision     BIGINT NOT NULL,
  body_hash    TEXT   NOT NULL,
  receipt_json TEXT   NOT NULL,
  surface      TEXT   NOT NULL,
  PRIMARY KEY (owner_scope, canvas_id, op_id)
);

-- History scans forward by revision inside one owner/canvas; the composite
-- index keeps that scan ordered without a sort step.
CREATE INDEX IF NOT EXISTS idx_canvas_commands_revision
  ON canvas_commands (owner_scope, canvas_id, revision);
