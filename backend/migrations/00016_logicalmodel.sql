-- Capability: logicalmodel. Owns immutable published revisions, routes, price
-- SKUs, route attempts and user groups. Cross-domain ids (channel models, tasks)
-- are indexed values only; no foreign keys cross a capability boundary.

CREATE TABLE IF NOT EXISTS logical_models (
  id                       TEXT PRIMARY KEY,
  code                     TEXT NOT NULL DEFAULT '',
  name                     TEXT NOT NULL DEFAULT '',
  icon                     TEXT NOT NULL DEFAULT '',
  description              TEXT NOT NULL DEFAULT '',
  capability               TEXT NOT NULL DEFAULT '',
  enabled                  BOOLEAN NOT NULL DEFAULT TRUE,
  sort_order               INTEGER NOT NULL DEFAULT 0,
  revision_sequence        BIGINT NOT NULL DEFAULT 0,
  active_revision_id       TEXT NOT NULL DEFAULT '',
  source_channel_model_id  TEXT NOT NULL DEFAULT '',
  price_policy             TEXT NOT NULL DEFAULT '',
  billing_mode             TEXT NOT NULL DEFAULT '',
  unit_price_microcredits  BIGINT NOT NULL DEFAULT 0,
  input_price_microcredits BIGINT NOT NULL DEFAULT 0,
  output_price_microcredits BIGINT NOT NULL DEFAULT 0,
  cached_price_microcredits BIGINT NOT NULL DEFAULT 0,
  cache_write_price_microcredits BIGINT NOT NULL DEFAULT 0,
  legacy_model_ids_json    TEXT NOT NULL DEFAULT '[]',
  archived_at              TEXT,
  created_at               TEXT NOT NULL,
  updated_at               TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_logical_models_active_code
  ON logical_models (code) WHERE archived_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_logical_models_capability
  ON logical_models (capability, enabled, sort_order);

CREATE TABLE IF NOT EXISTS logical_model_revisions (
  id                    TEXT PRIMARY KEY,
  logical_model_id      TEXT NOT NULL,
  version               BIGINT NOT NULL,
  capability_spec_json  TEXT NOT NULL DEFAULT '{}',
  default_options_json  TEXT NOT NULL DEFAULT '{}',
  created_by            TEXT NOT NULL DEFAULT '',
  created_at            TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_logical_model_revisions_version
  ON logical_model_revisions (logical_model_id, version);
CREATE INDEX IF NOT EXISTS idx_logical_model_revisions_model
  ON logical_model_revisions (logical_model_id, version DESC);

CREATE TABLE IF NOT EXISTS logical_model_routes (
  id                         TEXT PRIMARY KEY,
  logical_model_revision_id  TEXT NOT NULL,
  channel_model_id           TEXT NOT NULL,
  enabled                    BOOLEAN NOT NULL DEFAULT TRUE,
  priority                   INTEGER NOT NULL DEFAULT 0,
  weight                     INTEGER NOT NULL DEFAULT 1,
  created_at                 TEXT NOT NULL,
  updated_at                 TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_logical_model_routes_revision_channel
  ON logical_model_routes (logical_model_revision_id, channel_model_id);
CREATE INDEX IF NOT EXISTS idx_logical_model_routes_revision
  ON logical_model_routes (logical_model_revision_id, enabled, priority DESC);

CREATE TABLE IF NOT EXISTS logical_model_price_skus (
  id                               TEXT PRIMARY KEY,
  logical_model_revision_id        TEXT NOT NULL,
  code                             TEXT NOT NULL DEFAULT '',
  name                             TEXT NOT NULL DEFAULT '',
  selector_key                     TEXT NOT NULL DEFAULT '',
  selector_json                    TEXT NOT NULL DEFAULT '{}',
  billing_mode                     TEXT NOT NULL DEFAULT '',
  unit_price_microcredits          BIGINT NOT NULL DEFAULT 0,
  input_token_price_microcredits   BIGINT NOT NULL DEFAULT 0,
  output_token_price_microcredits  BIGINT NOT NULL DEFAULT 0,
  cached_token_price_microcredits  BIGINT NOT NULL DEFAULT 0,
  priority                         INTEGER NOT NULL DEFAULT 0,
  enabled                          BOOLEAN NOT NULL DEFAULT TRUE,
  version                          BIGINT NOT NULL DEFAULT 1,
  created_at                       TEXT NOT NULL,
  updated_at                       TEXT NOT NULL,
  deleted_at                       TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_logical_model_price_skus_active
  ON logical_model_price_skus (logical_model_revision_id, code) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_logical_model_price_skus_selector
  ON logical_model_price_skus (logical_model_revision_id, selector_key, priority DESC);

CREATE TABLE IF NOT EXISTS route_attempts (
  id                          TEXT PRIMARY KEY,
  task_id                     TEXT NOT NULL,
  route_run                   INTEGER NOT NULL DEFAULT 0,
  attempt_number              INTEGER NOT NULL DEFAULT 1,
  logical_model_id            TEXT NOT NULL DEFAULT '',
  logical_model_revision_id   TEXT NOT NULL DEFAULT '',
  route_id                    TEXT NOT NULL DEFAULT '',
  channel_model_id            TEXT NOT NULL DEFAULT '',
  channel_id                  TEXT NOT NULL DEFAULT '',
  status                      TEXT NOT NULL DEFAULT 'selected',
  dispatch_state              TEXT NOT NULL DEFAULT 'not_sent',
  provider_request_id         TEXT NOT NULL DEFAULT '',
  failure_code                TEXT NOT NULL DEFAULT '',
  failure_message             TEXT NOT NULL DEFAULT '',
  started_at                  TEXT NOT NULL,
  completed_at                TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_route_attempts_identity
  ON route_attempts (task_id, route_run, attempt_number);
CREATE INDEX IF NOT EXISTS idx_route_attempts_task_run
  ON route_attempts (task_id, route_run, attempt_number DESC);

CREATE TABLE IF NOT EXISTS user_groups (
  id                 TEXT PRIMARY KEY,
  code               TEXT NOT NULL,
  name               TEXT NOT NULL DEFAULT '',
  description        TEXT NOT NULL DEFAULT '',
  badge_label        TEXT NOT NULL DEFAULT '',
  badge_style        TEXT NOT NULL DEFAULT 'none',
  sort_order         INTEGER NOT NULL DEFAULT 0,
  ratio_basis_points BIGINT NOT NULL DEFAULT 10000,
  points_per_usd     BIGINT NOT NULL DEFAULT 7000000,
  points_per_cny     BIGINT NOT NULL DEFAULT 1000000,
  all_channels       BOOLEAN NOT NULL DEFAULT TRUE,
  model_overrides_json TEXT NOT NULL DEFAULT '[]',
  created_at         TEXT NOT NULL,
  updated_at         TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_user_groups_code ON user_groups (code) WHERE code <> '';
CREATE INDEX IF NOT EXISTS idx_user_groups_sort ON user_groups (sort_order, code);

CREATE TABLE IF NOT EXISTS user_group_channels (
  group_id   TEXT NOT NULL,
  channel_id TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (group_id, channel_id)
);

CREATE INDEX IF NOT EXISTS idx_user_group_channels_channel ON user_group_channels (channel_id);
