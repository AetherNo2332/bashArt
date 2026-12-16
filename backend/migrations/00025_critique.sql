-- Domain: critique. Owns immutable rubric/report versions and the revisioned
-- review job / step progress of the independent asset critique entry.
-- Cross-domain ids (task ids, owner ids) are stored as plain indexed values,
-- never as database-level links to another domain's tables.

CREATE TABLE IF NOT EXISTS critique_rubrics (
  version      TEXT PRIMARY KEY,
  payload_json TEXT NOT NULL,
  created_at   TEXT NOT NULL
);

CREATE TABLE IF NOT EXISTS critique_reports (
  id                TEXT PRIMARY KEY,
  owner_user_id     TEXT NOT NULL,
  scope_type        TEXT NOT NULL,
  scope_id          TEXT NOT NULL,
  source_object_id  TEXT NOT NULL,
  source_version    TEXT NOT NULL,
  source_kind       TEXT NOT NULL,
  version           BIGINT NOT NULL,
  input_fingerprint TEXT NOT NULL,
  rubric_version    TEXT NOT NULL,
  status            TEXT NOT NULL,
  payload_json      TEXT NOT NULL,
  created_at        TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_critique_reports_lineage_version
  ON critique_reports (owner_user_id, scope_type, scope_id, source_object_id, version);

CREATE UNIQUE INDEX IF NOT EXISTS idx_critique_reports_one_current
  ON critique_reports (owner_user_id, scope_type, scope_id, source_object_id)
  WHERE status = 'current';

CREATE INDEX IF NOT EXISTS idx_critique_reports_owner_created
  ON critique_reports (owner_user_id, created_at);

CREATE TABLE IF NOT EXISTS critique_review_jobs (
  id                      TEXT PRIMARY KEY,
  owner_user_id           TEXT NOT NULL,
  scope_type              TEXT NOT NULL,
  scope_id                TEXT NOT NULL,
  source_object_id        TEXT NOT NULL,
  source_version          TEXT NOT NULL,
  source_kind             TEXT NOT NULL,
  input_fingerprint       TEXT NOT NULL,
  rubric_version          TEXT NOT NULL,
  intent_json             TEXT NOT NULL DEFAULT '{}',
  max_charge_microcredits BIGINT NOT NULL DEFAULT 0,
  request_key             TEXT NOT NULL DEFAULT '',
  request_hash            TEXT NOT NULL DEFAULT '',
  status                  TEXT NOT NULL,
  revision                BIGINT NOT NULL DEFAULT 1,
  report_id               TEXT NOT NULL DEFAULT '',
  error_code              TEXT NOT NULL DEFAULT '',
  created_at              TEXT NOT NULL,
  updated_at              TEXT NOT NULL,
  finished_at             TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_critique_review_jobs_request
  ON critique_review_jobs (owner_user_id, request_key)
  WHERE request_key <> '';

CREATE INDEX IF NOT EXISTS idx_critique_review_jobs_owner_source
  ON critique_review_jobs (owner_user_id, scope_type, scope_id, source_object_id, created_at);

CREATE INDEX IF NOT EXISTS idx_critique_review_jobs_report
  ON critique_review_jobs (owner_user_id, report_id);

CREATE TABLE IF NOT EXISTS critique_review_steps (
  id                  TEXT PRIMARY KEY,
  job_id              TEXT NOT NULL,
  owner_user_id       TEXT NOT NULL,
  seq                 BIGINT NOT NULL DEFAULT 0,
  kind                TEXT NOT NULL,
  dimension           TEXT NOT NULL DEFAULT '',
  status              TEXT NOT NULL,
  task_id             TEXT NOT NULL DEFAULT '',
  idempotency_key     TEXT NOT NULL,
  input_fingerprint   TEXT NOT NULL,
  input_json          TEXT NOT NULL DEFAULT '{}',
  result_json         TEXT NOT NULL DEFAULT '',
  budget_microcredits BIGINT NOT NULL DEFAULT 0,
  attempt             BIGINT NOT NULL DEFAULT 0,
  revision            BIGINT NOT NULL DEFAULT 1,
  error_code          TEXT NOT NULL DEFAULT '',
  created_at          TEXT NOT NULL,
  updated_at          TEXT NOT NULL,
  finished_at         TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_critique_review_steps_plan
  ON critique_review_steps (job_id, kind, dimension);

CREATE UNIQUE INDEX IF NOT EXISTS idx_critique_review_steps_idempotency
  ON critique_review_steps (owner_user_id, idempotency_key);

CREATE INDEX IF NOT EXISTS idx_critique_review_steps_job_order
  ON critique_review_steps (job_id, seq);
