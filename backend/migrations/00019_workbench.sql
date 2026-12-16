-- Domain: workbench. Owns workbench tools, reusable presets and the batch
-- submission ledger. Cross-domain ids are plain values with indexes only.

CREATE TABLE IF NOT EXISTS workbench_tools (
  id                TEXT PRIMARY KEY,
  kind              TEXT NOT NULL,
  category_id       TEXT NOT NULL DEFAULT '',
  name              TEXT NOT NULL,
  subtitle          TEXT NOT NULL DEFAULT '',
  description       TEXT NOT NULL DEFAULT '',
  icon_resource_id  TEXT NOT NULL DEFAULT '',
  cover_resource_id TEXT NOT NULL DEFAULT '',
  sort_order        INTEGER NOT NULL DEFAULT 0,
  capability_json   TEXT NOT NULL DEFAULT '{}',
  guide_json        TEXT NOT NULL DEFAULT '{}',
  enabled           BOOLEAN NOT NULL DEFAULT TRUE,
  version           BIGINT NOT NULL DEFAULT 1,
  created_by        TEXT NOT NULL DEFAULT '',
  updated_by        TEXT NOT NULL DEFAULT '',
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_workbench_tools_kind_sort
  ON workbench_tools (kind, sort_order, created_at);

CREATE TABLE IF NOT EXISTS workbench_presets (
  id                  TEXT PRIMARY KEY,
  tool_id             TEXT NOT NULL,
  name                TEXT NOT NULL,
  summary             TEXT NOT NULL DEFAULT '',
  prompt_template     TEXT NOT NULL DEFAULT '',
  default_params_json TEXT NOT NULL DEFAULT '{}',
  sort_order          INTEGER NOT NULL DEFAULT 0,
  enabled             BOOLEAN NOT NULL DEFAULT TRUE,
  version             BIGINT NOT NULL DEFAULT 1,
  created_by          TEXT NOT NULL DEFAULT '',
  updated_by          TEXT NOT NULL DEFAULT '',
  created_at          TEXT NOT NULL,
  updated_at          TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_workbench_presets_tool_sort
  ON workbench_presets (tool_id, sort_order, created_at);

CREATE TABLE IF NOT EXISTS workbench_submissions (
  id           TEXT PRIMARY KEY,
  user_id      TEXT NOT NULL,
  batch_id     TEXT NOT NULL DEFAULT '',
  batch_index  INTEGER NOT NULL DEFAULT 0,
  batch_count  INTEGER NOT NULL DEFAULT 1,
  task_id      TEXT NOT NULL,
  tool_id      TEXT NOT NULL DEFAULT '',
  preset_id    TEXT NOT NULL DEFAULT '',
  request_hash TEXT NOT NULL,
  created_at   TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_workbench_submissions_batch
  ON workbench_submissions (user_id, batch_id, batch_index)
  WHERE batch_id <> '';
CREATE UNIQUE INDEX IF NOT EXISTS idx_workbench_submissions_task
  ON workbench_submissions (task_id)
  WHERE task_id <> '';
CREATE INDEX IF NOT EXISTS idx_workbench_submissions_user_created
  ON workbench_submissions (user_id, created_at DESC);
