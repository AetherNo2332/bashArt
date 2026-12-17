package store

import (
	"context"
	"database/sql"
	"encoding/base64"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/foundation/tx"
)

const sessionColumns = `id, user_id, scope_type, scope_id, definition_id, definition_version,
 title, status, created_at, updated_at, archived_at, deleted_at`

type scanner interface {
	Scan(dest ...any) error
}

func scanSession(sc scanner) (Session, error) {
	var out Session
	var created, updated string
	var archived, deleted sql.NullString
	err := sc.Scan(&out.ID, &out.UserID, &out.ScopeType, &out.ScopeID, &out.DefinitionID,
		&out.DefinitionVersion, &out.Title, &out.Status, &created, &updated, &archived, &deleted)
	if err != nil {
		return Session{}, err
	}
	if out.CreatedAt, err = parseStamp(created); err != nil {
		return Session{}, err
	}
	if out.UpdatedAt, err = parseStamp(updated); err != nil {
		return Session{}, err
	}
	if out.ArchivedAt, err = parseNullableStamp(archived); err != nil {
		return Session{}, err
	}
	if out.DeletedAt, err = parseNullableStamp(deleted); err != nil {
		return Session{}, err
	}
	return out, nil
}

func validateNewSession(s Session) error {
	if strings.TrimSpace(s.ID) == "" || strings.TrimSpace(s.UserID) == "" ||
		strings.TrimSpace(s.ScopeType) == "" || strings.TrimSpace(s.ScopeID) == "" ||
		strings.TrimSpace(s.DefinitionID) == "" || s.DefinitionVersion < 1 {
		return fmt.Errorf("%w: session id/owner/scope/definition are required", ErrConflict)
	}
	return nil
}

// CreateSession inserts the session row and its queue control row in one
// transaction. A failure after the first INSERT rolls back the session too.
func (s *S) CreateSession(ctx context.Context, session Session) error {
	if err := validateNewSession(session); err != nil {
		return err
	}
	now := s.nowUTC()
	if session.CreatedAt.IsZero() {
		session.CreatedAt = now
	}
	if session.UpdatedAt.IsZero() {
		session.UpdatedAt = session.CreatedAt
	}
	if session.Status == "" {
		session.Status = "active"
	}
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_sessions
 (id, user_id, scope_type, scope_id, definition_id, definition_version, title, status,
  created_at, updated_at, archived_at, deleted_at)
 VALUES (?,?,?,?,?,?,?,?,?,?,?,?)`),
			session.ID, session.UserID, session.ScopeType, session.ScopeID, session.DefinitionID,
			session.DefinitionVersion, session.Title, session.Status, stamp(session.CreatedAt),
			stamp(session.UpdatedAt), isoPtr(session.ArchivedAt), isoPtr(session.DeletedAt)); err != nil {
			return fmt.Errorf("agent/store: insert session: %w", err)
		}
		if _, err := txn.Exec(ctx, s.sql(`INSERT INTO agent_session_queues
 (session_id, user_id, paused, revision, active_run_id, updated_at) VALUES (?,?,?,?,?,?)`),
			session.ID, session.UserID, 0, 0, "", stamp(session.UpdatedAt)); err != nil {
			return fmt.Errorf("agent/store: insert queue control: %w", err)
		}
		return nil
	})
}

// GetSession returns the session only for its owner (wrong owner = not found).
func (s *S) GetSession(ctx context.Context, userID, id string) (Session, error) {
	rows, err := s.db.Query(ctx, s.sql(`SELECT `+sessionColumns+` FROM agent_sessions WHERE id=? AND user_id=?`), id, userID)
	if err != nil {
		return Session{}, fmt.Errorf("agent/store: get session: %w", err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Session{}, err
		}
		return Session{}, ErrNotFound
	}
	out, err := scanSession(rows)
	if err != nil {
		return Session{}, err
	}
	return out, rows.Err()
}

// ListSessions lists the owner's non-deleted sessions, newest first. When
// scopeType is non-empty the list is restricted to that exact scope.
func encodeSessionCursor(sess Session) string {
	raw := stamp(sess.UpdatedAt) + "|" + sess.ID
	return base64.RawURLEncoding.EncodeToString([]byte(raw))
}

func decodeSessionCursor(cursor string) (updatedAt, id string, err error) {
	raw, err := base64.RawURLEncoding.DecodeString(cursor)
	if err != nil {
		return "", "", fmt.Errorf("%w: invalid session cursor", ErrInvalid)
	}
	parts := strings.SplitN(string(raw), "|", 2)
	if len(parts) != 2 || strings.TrimSpace(parts[0]) == "" || strings.TrimSpace(parts[1]) == "" {
		return "", "", fmt.Errorf("%w: invalid session cursor", ErrInvalid)
	}
	if _, err := parseStamp(parts[0]); err != nil {
		return "", "", fmt.Errorf("%w: invalid session cursor", ErrInvalid)
	}
	return parts[0], parts[1], nil
}

// ListSessions is the first page (no cursor) convenience.
func (s *S) ListSessions(ctx context.Context, userID, scopeType, scopeID string, limit int) ([]Session, error) {
	out, _, err := s.ListSessionsPage(ctx, userID, scopeType, scopeID, "", limit)
	return out, err
}

// ListSessionsPage returns one keyset page of the owner's non-deleted sessions,
// newest first (updated_at DESC, id DESC). The opaque next cursor is generated
// only here; a caller never constructs or parses it. A bad cursor is refused.
func (s *S) ListSessionsPage(ctx context.Context, userID, scopeType, scopeID, cursor string, limit int) ([]Session, string, error) {
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	query := `SELECT ` + sessionColumns + ` FROM agent_sessions WHERE user_id=? AND deleted_at IS NULL`
	args := []any{userID}
	if scopeType != "" {
		query += ` AND scope_type=? AND scope_id=?`
		args = append(args, scopeType, scopeID)
	}
	if cursor != "" {
		updatedAt, id, err := decodeSessionCursor(cursor)
		if err != nil {
			return nil, "", err
		}
		query += ` AND (updated_at < ? OR (updated_at = ? AND id < ?))`
		args = append(args, updatedAt, updatedAt, id)
	}
	query += ` ORDER BY updated_at DESC, id DESC LIMIT ?`
	args = append(args, limit+1)
	rows, err := s.db.Query(ctx, s.sql(query), args...)
	if err != nil {
		return nil, "", fmt.Errorf("agent/store: list sessions: %w", err)
	}
	defer rows.Close()
	out := make([]Session, 0)
	for rows.Next() {
		sess, err := scanSession(rows)
		if err != nil {
			return nil, "", err
		}
		out = append(out, sess)
	}
	if err := rows.Err(); err != nil {
		return nil, "", err
	}
	next := ""
	if len(out) > limit {
		out = out[:limit]
		next = encodeSessionCursor(out[len(out)-1])
	}
	return out, next, nil
}

// RenameSession updates the title only for the owner.
func (s *S) RenameSession(ctx context.Context, userID, id, title string) (Session, error) {
	now := stamp(s.nowUTC())
	n, err := s.db.Exec(ctx, s.sql(`UPDATE agent_sessions SET title=?, updated_at=? WHERE id=? AND user_id=? AND deleted_at IS NULL`),
		title, now, id, userID)
	if err != nil {
		return Session{}, fmt.Errorf("agent/store: rename session: %w", err)
	}
	if n == 0 {
		return Session{}, ErrNotFound
	}
	return s.GetSession(ctx, userID, id)
}

// ArchiveSession marks the owner's session archived. Re-archiving is idempotent.
func (s *S) ArchiveSession(ctx context.Context, userID, id string) (Session, error) {
	sess, err := s.GetSession(ctx, userID, id)
	if err != nil {
		return Session{}, err
	}
	if sess.DeletedAt != nil {
		return Session{}, ErrNotFound
	}
	if sess.Status == "archived" {
		return sess, nil
	}
	now := s.nowUTC()
	if _, err := s.db.Exec(ctx, s.sql(`UPDATE agent_sessions SET status='archived', archived_at=?, updated_at=? WHERE id=? AND user_id=?`),
		stamp(now), stamp(now), id, userID); err != nil {
		return Session{}, fmt.Errorf("agent/store: archive session: %w", err)
	}
	return s.GetSession(ctx, userID, id)
}

// SoftDeleteSession sets the delete marker (re-entrant) and marks the
// session's runs cleanup_pending. Cleanup of dependent rows is the separate
// idempotent resumer CleanupDeletedSessions (T29); it keeps the marker while a
// run is live or a receipt intent is unresolved.
func (s *S) SoftDeleteSession(ctx context.Context, userID, id string) (Session, error) {
	if _, err := s.GetSession(ctx, userID, id); err != nil {
		return Session{}, err
	}
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		sess, err := s.liveSessionTx(ctx, txn, userID, id)
		if err != nil {
			if err == ErrNotFound {
				// Already soft-deleted: idempotent no-op.
				return nil
			}
			return err
		}
		now := stamp(s.nowUTC())
		if _, err := txn.Exec(ctx, s.sql(`UPDATE agent_sessions SET deleted_at=?, updated_at=? WHERE id=? AND user_id=? AND deleted_at IS NULL`),
			now, now, sess.ID, userID); err != nil {
			return fmt.Errorf("agent/store: soft delete session: %w", err)
		}
		if _, err := txn.Exec(ctx, s.sql(`UPDATE agent_runs SET cleanup_pending=1, updated_at=? WHERE session_id=? AND user_id=?`),
			now, sess.ID, userID); err != nil {
			return fmt.Errorf("agent/store: mark cleanup pending: %w", err)
		}
		return nil
	})
	if err != nil {
		return Session{}, err
	}
	return s.GetSession(ctx, userID, id)
}

// sessionForUser loads a live session inside a transaction.
func (s *S) liveSessionTx(ctx context.Context, txn tx.Tx, userID, id string) (Session, error) {
	rows, err := txn.Query(ctx, s.sql(`SELECT `+sessionColumns+` FROM agent_sessions WHERE id=? AND user_id=?`), id, userID)
	if err != nil {
		return Session{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Session{}, err
		}
		return Session{}, ErrNotFound
	}
	sess, err := scanSession(rows)
	if err != nil {
		return Session{}, err
	}
	if sess.DeletedAt != nil {
		return Session{}, ErrNotFound
	}
	return sess, rows.Err()
}

var _ = errors.Is
var _ = time.Time{}
