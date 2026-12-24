-- 00083_feedback: the submitter's identity snapshot and the optional
-- reachability note frozen onto the feedback row.
--
-- Ownership: capability/feedback. user_name / user_email are point-in-time
-- copies of the facts the identity capability minted at session resolution;
-- the read path never joins the identity table. contact is the submitter's
-- own reachability note. No cross-domain keys are declared.
--
-- Column semantics:
--   user_name   snapshot of the resolved account's username at submit time.
--               Empty string means "no snapshot name" (port not wired or
--               identity fact absent); it is never read back from users.
--   user_email  snapshot of the resolved account's email at submit time.
--               Same empty-string convention as user_name.
--   contact     the submitter-supplied reachability note. An empty contact
--               falls back to the snapshot email, then the snapshot username,
--               at submission time; the stored column is the final value.
--
-- Backfill semantics for rows that existed before this migration: all three
-- columns take their empty-string default, which means "no snapshot / no
-- contact", not a blank identity fact.
--
-- Keyword search: the administrator listing matches the free-text keyword
-- against title / content / contact. No index is added: a leading wildcard
-- LIKE cannot use a B-tree index on either dialect.
--
-- Portable SQLite + Postgres: plain ALTER TABLE ADD COLUMN, no partial index
-- and no dialect-specific syntax.

ALTER TABLE user_feedback ADD COLUMN user_name TEXT NOT NULL DEFAULT '';
ALTER TABLE user_feedback ADD COLUMN user_email TEXT NOT NULL DEFAULT '';
ALTER TABLE user_feedback ADD COLUMN contact TEXT NOT NULL DEFAULT '';
