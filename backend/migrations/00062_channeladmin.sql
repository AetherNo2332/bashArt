-- Capability: channeladmin. Extend the redacted upstream call log with the
-- metadata needed by the admin read axis (list / detail / stats / CSV export).
-- The request/response bodies are deliberately NOT persisted: they may carry
-- secrets or personal data; only metadata and a sanitized error summary are
-- retained. Columns are additive TEXT defaults so existing rows backfill empty.

ALTER TABLE api_call_logs ADD COLUMN operation TEXT NOT NULL DEFAULT '';
ALTER TABLE api_call_logs ADD COLUMN provider_request_id TEXT NOT NULL DEFAULT '';
ALTER TABLE api_call_logs ADD COLUMN method TEXT NOT NULL DEFAULT '';
ALTER TABLE api_call_logs ADD COLUMN endpoint_path TEXT NOT NULL DEFAULT '';

CREATE INDEX IF NOT EXISTS idx_api_call_logs_status ON api_call_logs (status, created_at);
CREATE INDEX IF NOT EXISTS idx_api_call_logs_model ON api_call_logs (model, created_at);
