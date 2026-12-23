-- Capability: task. Durable execution attempts and idempotent retry requests.
--
-- Each requeue records one task_retry_requests row scoped uniquely by
-- (task_id, idempotency_key) and inserts the queued task_attempts row for the
-- next attempt_no while atomically transitioning tasks from failed/canceled ->
-- queued, incrementing control_epoch on both tasks and task_control_bindings,
-- and clearing any stale lease owner/expiry.

CREATE TABLE IF NOT EXISTS task_attempts (
  attempt_id     TEXT PRIMARY KEY,
  task_id        TEXT NOT NULL,
  attempt_no     INTEGER NOT NULL,
  worker_id      TEXT NOT NULL DEFAULT '',
  lease_epoch    BIGINT NOT NULL DEFAULT 0,
  status         TEXT NOT NULL,
  error_code     TEXT NOT NULL DEFAULT '',
  error_message  TEXT NOT NULL DEFAULT '',
  started_at     TEXT NOT NULL DEFAULT '',
  finished_at    TEXT NOT NULL DEFAULT ''
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_attempts_task_no
  ON task_attempts (task_id, attempt_no);
CREATE INDEX IF NOT EXISTS idx_task_attempts_task_status
  ON task_attempts (task_id, status);

CREATE TABLE IF NOT EXISTS task_retry_requests (
  request_id       TEXT PRIMARY KEY,
  task_id          TEXT NOT NULL,
  idempotency_key  TEXT NOT NULL,
  actor_user_id    TEXT NOT NULL,
  reason           TEXT NOT NULL DEFAULT '',
  attempt_no       INTEGER NOT NULL,
  lease_epoch      BIGINT NOT NULL,
  created_at       TEXT NOT NULL
);

CREATE UNIQUE INDEX IF NOT EXISTS idx_task_retry_requests_task_key
  ON task_retry_requests (task_id, idempotency_key);
CREATE INDEX IF NOT EXISTS idx_task_retry_requests_task_created
  ON task_retry_requests (task_id, created_at);
