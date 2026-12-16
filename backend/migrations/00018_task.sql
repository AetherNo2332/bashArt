-- Capability: task. Owns the single task control plane: task rows, the
-- control-authority binding, idempotency/authorization ceilings, text deltas
-- and task logs. Cross-domain ids are stored as indexed values only.

CREATE TABLE IF NOT EXISTS tasks (
  id                             TEXT PRIMARY KEY,
  owner_kind                     TEXT NOT NULL,
  user_id                        TEXT NOT NULL,
  target_kind                    TEXT NOT NULL,
  target_id                      TEXT NOT NULL,
  consumer_kind                  TEXT NOT NULL,
  grant_id                       TEXT NOT NULL,
  grant_subject                  TEXT NOT NULL DEFAULT '',
  control_epoch                  BIGINT NOT NULL DEFAULT 0,
  workbench_kind                 TEXT NOT NULL DEFAULT '',
  application                    TEXT NOT NULL DEFAULT '',
  business_ref                   TEXT NOT NULL DEFAULT '',
  authorized_charge_microcredits BIGINT NOT NULL DEFAULT 0,
  type                           TEXT NOT NULL,
  capability                     TEXT NOT NULL DEFAULT '',
  model                          TEXT NOT NULL DEFAULT '',
  protocol                       TEXT NOT NULL DEFAULT '',
  status                         TEXT NOT NULL,
  stage                          TEXT NOT NULL DEFAULT '',
  progress                       INTEGER NOT NULL DEFAULT 0,
  operation                      TEXT NOT NULL DEFAULT '',
  logical_model_id               TEXT NOT NULL DEFAULT '',
  logical_model_revision_id      TEXT NOT NULL DEFAULT '',
  route_id                       TEXT NOT NULL DEFAULT '',
  channel_model_id               TEXT NOT NULL DEFAULT '',
  channel_id                     TEXT NOT NULL DEFAULT '',
  route_run                      INTEGER NOT NULL DEFAULT 0,
  billing_order_id               TEXT NOT NULL DEFAULT '',
  provider_request_id            TEXT NOT NULL DEFAULT '',
  provider_cancel_status         TEXT NOT NULL DEFAULT '',
  media_recovery_json            TEXT NOT NULL DEFAULT '',
  input_json                     TEXT NOT NULL DEFAULT '{}',
  plan_json                      TEXT NOT NULL DEFAULT '{}',
  result_json                    TEXT NOT NULL DEFAULT '',
  error_text                     TEXT NOT NULL DEFAULT '',
  poll_state_json                TEXT NOT NULL DEFAULT '',
  lease_owner                    TEXT NOT NULL DEFAULT '',
  lease_expires_at               TEXT,
  attempts                       INTEGER NOT NULL DEFAULT 0,
  created_at                     TEXT NOT NULL,
  updated_at                     TEXT NOT NULL,
  started_at                     TEXT,
  completed_at                   TEXT
);

CREATE INDEX IF NOT EXISTS idx_tasks_status_created
  ON tasks (status, created_at);
CREATE INDEX IF NOT EXISTS idx_tasks_user_created
  ON tasks (user_id, created_at DESC);
CREATE INDEX IF NOT EXISTS idx_tasks_billing_order
  ON tasks (billing_order_id);
CREATE INDEX IF NOT EXISTS idx_tasks_lease
  ON tasks (lease_owner, lease_expires_at);
CREATE UNIQUE INDEX IF NOT EXISTS idx_tasks_idempotency_reference
  ON tasks (id);

CREATE TABLE IF NOT EXISTS task_control_bindings (
  task_id               TEXT PRIMARY KEY,
  owner_kind            TEXT NOT NULL,
  owner_id              TEXT NOT NULL,
  target_kind           TEXT NOT NULL,
  target_id             TEXT NOT NULL,
  consumer_kind         TEXT NOT NULL,
  grant_id              TEXT NOT NULL,
  grant_subject         TEXT NOT NULL,
  capabilities_json     TEXT NOT NULL DEFAULT '[]',
  epoch                 BIGINT NOT NULL DEFAULT 1,
  grant_expires_at      TEXT NOT NULL,
  idempotency_key_hash  TEXT NOT NULL,
  resolution_version    BIGINT NOT NULL DEFAULT 1,
  created_at            TEXT NOT NULL,
  updated_at            TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_task_bindings_owner
  ON task_control_bindings (owner_id, created_at);

CREATE TABLE IF NOT EXISTS task_idempotency (
  id                         TEXT PRIMARY KEY,
  key_hash                   TEXT NOT NULL,
  fingerprint                TEXT NOT NULL,
  task_id                    TEXT NOT NULL,
  owner_kind                 TEXT NOT NULL,
  owner_id                   TEXT NOT NULL,
  consumer_kind              TEXT NOT NULL,
  target_kind                TEXT NOT NULL,
  target_id                  TEXT NOT NULL,
  actor                      TEXT NOT NULL,
  client_id                  TEXT NOT NULL DEFAULT '',
  operation_id               TEXT NOT NULL DEFAULT '',
  application                TEXT NOT NULL DEFAULT '',
  business_ref               TEXT NOT NULL DEFAULT '',
  max_charge_set             BOOLEAN NOT NULL DEFAULT FALSE,
  max_charge_microcredits    BIGINT NOT NULL DEFAULT 0,
  created_at                 TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_idempotency_key
  ON task_idempotency (key_hash);
CREATE UNIQUE INDEX IF NOT EXISTS idx_task_idempotency_task
  ON task_idempotency (task_id);

CREATE TABLE IF NOT EXISTS task_text_deltas (
  task_id    TEXT NOT NULL,
  sequence   BIGINT NOT NULL,
  delta      TEXT NOT NULL,
  created_at TEXT NOT NULL,
  PRIMARY KEY (task_id, sequence)
);

CREATE TABLE IF NOT EXISTS task_logs (
  id           TEXT PRIMARY KEY,
  task_id      TEXT NOT NULL,
  level        TEXT NOT NULL,
  message      TEXT NOT NULL,
  payload_json TEXT NOT NULL DEFAULT '{}',
  created_at   TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_task_logs_task_created
  ON task_logs (task_id, created_at);
