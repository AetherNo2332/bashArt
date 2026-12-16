-- Capability: channeladmin. Owns the system-channel directory, channel models,
-- declarative price tiers and the redacted upstream call log. Secrets stay in
-- model_channels and are never selected by the display projections.

CREATE TABLE IF NOT EXISTS model_channels (
  id                TEXT PRIMARY KEY,
  user_id           TEXT NOT NULL DEFAULT '',
  scope             TEXT NOT NULL DEFAULT 'system',
  enabled           BOOLEAN NOT NULL DEFAULT TRUE,
  name              TEXT NOT NULL DEFAULT '',
  sort_order        INTEGER NOT NULL DEFAULT 0,
  base_url          TEXT NOT NULL DEFAULT '',
  api_key           TEXT NOT NULL DEFAULT '',
  secret_key        TEXT NOT NULL DEFAULT '',
  api_format        TEXT NOT NULL DEFAULT '',
  concurrency_limit INTEGER NOT NULL DEFAULT 0,
  proxy_url         TEXT NOT NULL DEFAULT '',
  models_json       TEXT NOT NULL DEFAULT '[]',
  retired_models_json TEXT NOT NULL DEFAULT '[]',
  headers_json      TEXT NOT NULL DEFAULT '{}',
  catalog_provider_id TEXT NOT NULL DEFAULT '',
  created_at        TEXT NOT NULL,
  updated_at        TEXT NOT NULL,
  deleted_at        TEXT
);

CREATE INDEX IF NOT EXISTS idx_model_channels_scope ON model_channels (scope, deleted_at);
CREATE INDEX IF NOT EXISTS idx_model_channels_enabled ON model_channels (enabled, deleted_at);

CREATE TABLE IF NOT EXISTS channel_models (
  id                               TEXT PRIMARY KEY,
  channel_id                       TEXT NOT NULL,
  model_key                        TEXT NOT NULL,
  provider_model_key               TEXT NOT NULL DEFAULT '',
  display_name                     TEXT NOT NULL DEFAULT '',
  channel_label                    TEXT NOT NULL DEFAULT '',
  tags_json                        TEXT NOT NULL DEFAULT '[]',
  description                      TEXT NOT NULL DEFAULT '',
  sort_order                       INTEGER NOT NULL DEFAULT 0,
  icon                             TEXT NOT NULL DEFAULT '',
  capability                       TEXT NOT NULL DEFAULT '',
  protocol                         TEXT NOT NULL DEFAULT '',
  billing_mode                     TEXT NOT NULL DEFAULT '',
  unit_price_microcredits          BIGINT NOT NULL DEFAULT 0,
  input_token_price_microcredits   BIGINT NOT NULL DEFAULT 0,
  output_token_price_microcredits  BIGINT NOT NULL DEFAULT 0,
  cached_token_price_microcredits  BIGINT NOT NULL DEFAULT 0,
  cache_write_token_price_microcredits BIGINT NOT NULL DEFAULT 0,
  price_configured                 BOOLEAN NOT NULL DEFAULT FALSE,
  enabled                          BOOLEAN NOT NULL DEFAULT TRUE,
  price_version                    INTEGER NOT NULL DEFAULT 0,
  price_currency                   TEXT NOT NULL DEFAULT 'credits',
  capability_config_json           TEXT NOT NULL DEFAULT '{}',
  capability_version               INTEGER NOT NULL DEFAULT 0,
  catalog_model_key                TEXT NOT NULL DEFAULT '',
  reference_video_billing          TEXT NOT NULL DEFAULT '',
  created_at                       TEXT NOT NULL,
  updated_at                       TEXT NOT NULL,
  deleted_at                       TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_channel_models_active_key
  ON channel_models (channel_id, model_key) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_channel_models_channel ON channel_models (channel_id, sort_order);
CREATE INDEX IF NOT EXISTS idx_channel_models_capability ON channel_models (capability, enabled, deleted_at);

CREATE TABLE IF NOT EXISTS channel_model_price_tiers (
  id                                               TEXT PRIMARY KEY,
  channel_model_id                                 TEXT NOT NULL,
  selector_key                                     TEXT NOT NULL DEFAULT '',
  selector_json                                    TEXT NOT NULL DEFAULT '{}',
  resolution                                       TEXT NOT NULL DEFAULT '',
  video_seconds                                    INTEGER NOT NULL DEFAULT 0,
  provider_model_key                               TEXT NOT NULL DEFAULT '',
  billing_mode                                     TEXT NOT NULL DEFAULT '',
  unit_price_microcredits                          BIGINT NOT NULL DEFAULT 0,
  input_token_price_microcredits                   BIGINT NOT NULL DEFAULT 0,
  output_token_price_microcredits                  BIGINT NOT NULL DEFAULT 0,
  cached_token_price_microcredits                  BIGINT NOT NULL DEFAULT 0,
  cache_write_token_price_microcredits             BIGINT NOT NULL DEFAULT 0,
  token_price_rules_enabled                        BOOLEAN NOT NULL DEFAULT FALSE,
  token_price_rules_json                           TEXT NOT NULL DEFAULT '{}',
  reference_video_unit_price_microcredits          BIGINT NOT NULL DEFAULT 0,
  reference_video_output_token_price_microcredits  BIGINT NOT NULL DEFAULT 0,
  price_configured                                 BOOLEAN NOT NULL DEFAULT FALSE,
  enabled                                          BOOLEAN NOT NULL DEFAULT TRUE,
  price_version                                    INTEGER NOT NULL DEFAULT 0,
  created_at                                       TEXT NOT NULL,
  updated_at                                       TEXT NOT NULL,
  deleted_at                                       TEXT
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_channel_price_tiers_active_selector
  ON channel_model_price_tiers (channel_model_id, selector_key) WHERE deleted_at IS NULL;
CREATE INDEX IF NOT EXISTS idx_channel_price_tiers_model ON channel_model_price_tiers (channel_model_id, enabled, deleted_at);

CREATE TABLE IF NOT EXISTS api_call_logs (
  id            TEXT PRIMARY KEY,
  user_id       TEXT NOT NULL DEFAULT '',
  trace_id      TEXT NOT NULL DEFAULT '',
  request_id    TEXT NOT NULL DEFAULT '',
  channel_id    TEXT NOT NULL DEFAULT '',
  task_id       TEXT NOT NULL DEFAULT '',
  capability    TEXT NOT NULL DEFAULT '',
  protocol      TEXT NOT NULL DEFAULT '',
  model         TEXT NOT NULL DEFAULT '',
  status        TEXT NOT NULL DEFAULT '',
  http_status   INTEGER NOT NULL DEFAULT 0,
  latency_ms    INTEGER NOT NULL DEFAULT 0,
  error_summary TEXT NOT NULL DEFAULT '',
  created_at    TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_api_call_logs_created ON api_call_logs (created_at);
CREATE INDEX IF NOT EXISTS idx_api_call_logs_channel ON api_call_logs (channel_id, created_at);
CREATE INDEX IF NOT EXISTS idx_api_call_logs_task ON api_call_logs (task_id);
