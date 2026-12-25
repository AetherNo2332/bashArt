-- 00080_feedback: one row per user-submitted feedback item and its
-- administrator handling state.
--
-- Ownership: capability/feedback. user_id / handled_by are opaque identity
-- values and attachment_resource_ids holds opaque asset resource ids; the
-- owning capabilities validate them, so no cross-domain keys are declared.
--
-- Attachment semantics: attachment_resource_ids is a JSON array of stored
-- resource ids ("[]" when the submission carried no attachment). The bytes
-- live in capability/assets; this table never stores a URL, a file name or a
-- blob, so an attachment whose resource is deleted is detectable through the
-- feedback module's delete-arbitration read.
--
-- Status vocabulary mirrors api.Status*: pending -> processing -> resolved,
-- with closed as the terminal "won't act" state. kind mirrors api.Kind*.
--
-- Column semantics:
--   admin_note  internal administrator note (never returned to the submitter).
--   reply       the administrator answer the submitter is allowed to read.
--               Empty string means "no reply yet".
--   replied_at  the instant the current reply was written; NULL whenever reply
--               is empty (clearing a reply clears the stamp with it).
--
-- List query shapes: the caller's own page filters by user_id and orders by
-- created_at descending; the administrator page filters by status and/or kind
-- with the same ordering. Keyword search matches title/content with LIKE and
-- intentionally adds no B-tree index. The three indexes below are exact matches.
--
-- Portable SQLite + Postgres: plain DDL with IF NOT EXISTS guards, plain
-- CREATE INDEX IF NOT EXISTS, no partial index and no dialect-specific syntax.

CREATE TABLE IF NOT EXISTS user_feedback (
  id                      TEXT PRIMARY KEY,
  user_id                 TEXT NOT NULL,
  title                   TEXT NOT NULL,
  content                 TEXT NOT NULL DEFAULT '',
  kind                    TEXT NOT NULL DEFAULT 'other'
                          CHECK (kind IN ('bug', 'feature', 'improvement', 'other')),
  status                  TEXT NOT NULL DEFAULT 'pending'
                          CHECK (status IN ('pending', 'processing', 'resolved', 'closed')),
  admin_note              TEXT NOT NULL DEFAULT '',
  reply                   TEXT NOT NULL DEFAULT '',
  replied_at              TEXT,
  handled_by              TEXT NOT NULL DEFAULT '',
  handled_at              TEXT,
  attachment_resource_ids TEXT NOT NULL DEFAULT '[]',
  created_at              TEXT NOT NULL,
  updated_at              TEXT NOT NULL
);

CREATE INDEX IF NOT EXISTS idx_user_feedback_user_created
  ON user_feedback (user_id, created_at);

CREATE INDEX IF NOT EXISTS idx_user_feedback_status_created
  ON user_feedback (status, created_at);

CREATE INDEX IF NOT EXISTS idx_user_feedback_kind_created
  ON user_feedback (kind, created_at);
