-- Capability: assets (W3-B probe persistence, resource storage location and
-- offload local-copy accounting).
--
-- Probe results need a durable home so BackfillProbe can read a row, probe the
-- stored bytes and write the verdict back. A resource starts in the local
-- storage location and is switched to object storage only when an offload
-- transfer succeeds against the same object key. The offload outbox records the
-- size of the local copy it owns so the fallback budget can be computed from the
-- copies that actually occupy disk (pending / failed / done-until-cleaned).

ALTER TABLE resources ADD COLUMN container TEXT NOT NULL DEFAULT '';
ALTER TABLE resources ADD COLUMN video_codec TEXT NOT NULL DEFAULT '';
ALTER TABLE resources ADD COLUMN audio_codec TEXT NOT NULL DEFAULT '';
ALTER TABLE resources ADD COLUMN width INTEGER NOT NULL DEFAULT 0;
ALTER TABLE resources ADD COLUMN height INTEGER NOT NULL DEFAULT 0;
ALTER TABLE resources ADD COLUMN duration_ms BIGINT NOT NULL DEFAULT 0;
ALTER TABLE resources ADD COLUMN fast_start INTEGER NOT NULL DEFAULT 0;
ALTER TABLE resources ADD COLUMN needs_transcode INTEGER NOT NULL DEFAULT 0;
ALTER TABLE resources ADD COLUMN probed_at TEXT NOT NULL DEFAULT '';
ALTER TABLE resources ADD COLUMN probe_error TEXT NOT NULL DEFAULT '';
ALTER TABLE resources ADD COLUMN storage_location TEXT NOT NULL DEFAULT 'local';

ALTER TABLE resource_offload_jobs ADD COLUMN size BIGINT NOT NULL DEFAULT 0;

-- One offload row per resource: a new fallback for the same local copy replaces
-- the pending/failed record instead of stacking rows, so the retained-copy
-- budget counts each local copy once.
CREATE UNIQUE INDEX IF NOT EXISTS idx_resource_offload_jobs_resource
  ON resource_offload_jobs (resource_id);
