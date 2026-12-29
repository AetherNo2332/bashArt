-- Capability: skills. Drops the never-written user_skill_states.agent_mode column.
-- The user skill state keeps only facts that have a real writer:
-- is_favorite / is_added (MarkFavorite / MarkAdded) and library_category_id
-- (AssignLibraryCategory). agent_mode had no API, UI or consumer.
--
-- Portable SQL: SQLite >= 3.35 and PostgreSQL both support DROP COLUMN; the
-- runner executes this file verbatim on both dialects.

ALTER TABLE user_skill_states DROP COLUMN agent_mode;
