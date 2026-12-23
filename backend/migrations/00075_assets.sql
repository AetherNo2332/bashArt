-- 00075_assets: management-facing resource read-model fact columns.
--
-- Ownership: capability/assets. The resources table already owns stored object
-- state; this migration appends the factual columns the management read model
-- needs (media type, logical size, physical placement, public link, lifecycle
-- status). No new table is created; no store/handler wiring is touched here.
--
-- Column semantics:
--   mime_type    media type recorded at ingest (e.g. image/png); empty string
--                means the fact is unknown.
--   size_bytes   original / display size in bytes (the size the consumer sees).
--                Distinct from stored_bytes: stored_bytes is the billable bytes
--                actually persisted (may differ after normalization, encoding,
--                or compression). An unknown size is recorded as 0.
--   provider     physical storage backend: local | aliyun | tencent | qiniu |
--                volcengine | s3. Empty string means the placement fact is
--                unknown.
--   bucket       storage bucket / container name for the object storage
--                backend; empty for local placement.
--   public_url   signed or permanent public link for the object; empty when no
--                link is published.
--   status       lifecycle state: ready | uploading | blocked. The CHECK
--                constraint runs on both SQLite and Postgres; the application
--                layer remains the authoritative writer and validates the same
--                vocabulary before a write.
--
-- Backfill semantics for rows that existed before this migration: every new
-- column takes its default — empty string, 0, or 'ready'. These defaults mark
-- "fact unknown", not a verified fact. The read model must degrade gracefully
-- on empty / zero values (derive what it can from the remaining columns) and
-- must not fabricate a mime type, size, placement, or public link.
--
-- Portable SQLite + Postgres: plain ALTER TABLE ADD COLUMN and a plain
-- CREATE INDEX IF NOT EXISTS; no partial index and no dialect-specific syntax.

ALTER TABLE resources ADD COLUMN mime_type TEXT NOT NULL DEFAULT '';
ALTER TABLE resources ADD COLUMN size_bytes BIGINT NOT NULL DEFAULT 0;
ALTER TABLE resources ADD COLUMN provider TEXT NOT NULL DEFAULT '';
ALTER TABLE resources ADD COLUMN bucket TEXT NOT NULL DEFAULT '';
ALTER TABLE resources ADD COLUMN public_url TEXT NOT NULL DEFAULT '';
ALTER TABLE resources ADD COLUMN status TEXT NOT NULL DEFAULT 'ready'
  CHECK (status IN ('ready', 'uploading', 'blocked'));

CREATE INDEX IF NOT EXISTS idx_resources_provider_status
  ON resources (provider, status);
