-- 00081_feedback: the administrator's user-visible reply, separate from the
-- internal administrator note.
--
-- Ownership: capability/feedback. No cross-domain keys are declared; only two
-- columns are appended to the table 00080 created.
--
-- Column semantics:
--   reply       the administrator answer the submitter is allowed to read.
--               Empty string means "no reply yet". It is a distinct field from
--               admin_note: admin_note stays internal and is never part of the
--               caller-facing projection, reply is.
--   replied_at  the instant the current reply was written; NULL whenever reply
--               is empty (clearing a reply clears the stamp with it).
--
-- Backfill semantics for rows that existed before this migration: both columns
-- take their default — empty string and NULL — which means "no reply yet", not
-- a reply that says nothing.
--
-- Keyword search: the administrator listing matches a free-text keyword against
-- title / content with a LIKE pattern. No index is added for it: a leading
-- wildcard LIKE cannot use a B-tree index on either dialect, so an index here
-- would only cost writes.
--
-- Portable SQLite + Postgres: plain ALTER TABLE ADD COLUMN, no partial index and
-- no dialect-specific syntax.

ALTER TABLE user_feedback ADD COLUMN reply TEXT NOT NULL DEFAULT '';
ALTER TABLE user_feedback ADD COLUMN replied_at TEXT;
