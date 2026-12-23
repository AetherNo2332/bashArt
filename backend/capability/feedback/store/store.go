// Package store is the SQL persistence adapter of capability/feedback. It owns
// the user_feedbacks table. Drivers are registered by cmd/, never here; the
// dialect is frozen by foundation/sqldb.Open on the injected tx.DB handle.
package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"bashart/backend/capability/feedback/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Deps is the store's complete dependency statement.
type Deps struct {
	DB tx.DB
}

// S is the feedback SQL store.
type S struct {
	db tx.DB
}

// ErrMissingDB is returned when the store is built without a database handle.
var ErrMissingDB = errors.New("feedback/store: Deps.DB is required")

// New validates Deps.DB and returns the store adapter.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	return &S{db: deps.DB}, nil
}

// Create inserts one feedback row and invokes then inside the same transaction.
func (s *S) Create(ctx context.Context, fb api.Feedback, then func(tx.Tx) error) (api.Feedback, error) {
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		_, err := txn.Exec(ctx, insertFeedbackSQL,
			fb.ID, fb.UserID, fb.Category, fb.Title, fb.Content, fb.Status,
			fb.AdminReply, fb.RepliedBy, nilTimePtr(fb.RepliedAt), nilTimePtr(fb.ArchivedAt),
			fb.Revision, sqldb.TimeText(fb.CreatedAt), sqldb.TimeText(fb.UpdatedAt),
		)
		if err != nil {
			if sqldb.IsUniqueViolation(err) {
				return api.ErrConflict
			}
			return err
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.Feedback{}, err
	}
	return fb, nil
}

// Get reads one feedback row by id. ok=false means no row exists.
func (s *S) Get(ctx context.Context, id string) (api.Feedback, bool, error) {
	rows, err := s.db.Query(ctx, getFeedbackSQL, id)
	if err != nil {
		return api.Feedback{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.Feedback{}, false, err
		}
		return api.Feedback{}, false, nil
	}
	fb, err := scanFeedback(rows)
	if err != nil {
		return api.Feedback{}, false, err
	}
	return fb, true, nil
}

// ListMine returns one page of feedback rows owned by userID.
func (s *S) ListMine(ctx context.Context, userID string, query api.ListMineQuery) ([]api.Feedback, int64, error) {
	where, args := buildWhere("", query.Status, "", userID)
	return s.pageQuery(ctx, where, args, query.Page, query.PageSize)
}

// AdminList returns one filtered page of all feedback rows.
func (s *S) AdminList(ctx context.Context, query api.AdminListQuery) ([]api.Feedback, int64, error) {
	where, args := buildWhere(query.Keyword, query.Status, query.Category, query.UserID)
	return s.pageQuery(ctx, where, args, query.Page, query.PageSize)
}

// Update persists mutable feedback triage fields only when revision matches
// expectedRevision, then invokes then inside the same transaction.
func (s *S) Update(ctx context.Context, fb api.Feedback, expectedRevision int64, then func(tx.Tx) error) (api.Feedback, error) {
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, updateFeedbackSQL,
			fb.Status, fb.AdminReply, fb.RepliedBy, nilTimePtr(fb.RepliedAt), nilTimePtr(fb.ArchivedAt),
			fb.Revision, sqldb.TimeText(fb.UpdatedAt), fb.ID, expectedRevision,
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			return classifyZeroRowWrite(ctx, txn, fb.ID, expectedRevision)
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.Feedback{}, err
	}
	return fb, nil
}

// Archive transitions a feedback row to archived when it is not yet archived
// and its stored revision matches expectedRevision. A row already archived at
// expectedRevision is returned unchanged without invoking then.
func (s *S) Archive(ctx context.Context, id string, archivedAt time.Time, expectedRevision int64, then func(tx.Tx) error) (api.Feedback, error) {
	var archived api.Feedback
	stamp := sqldb.TimeText(archivedAt)
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, archiveFeedbackSQL, stamp, stamp, id, expectedRevision)
		if err != nil {
			return err
		}
		if affected == 0 {
			current, ok, err := getInTx(ctx, txn, id)
			if err != nil {
				return err
			}
			if !ok {
				return api.ErrNotFound
			}
			if current.Revision != expectedRevision {
				return api.ErrConflict
			}
			if current.Status == api.StatusArchived {
				archived = current
				return nil
			}
			return api.ErrConflict
		}
		current, ok, err := getInTx(ctx, txn, id)
		if err != nil {
			return err
		}
		if !ok {
			return api.ErrNotFound
		}
		archived = current
		if then != nil {
			return then(txn)
		}
		return nil
	})
	if err != nil {
		return api.Feedback{}, err
	}
	return archived, nil
}

// Delete removes one feedback row and invokes then inside the same transaction.
func (s *S) Delete(ctx context.Context, id string, then func(tx.Tx) error) error {
	return s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, deleteFeedbackSQL, id)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrNotFound
		}
		if then != nil {
			return then(txn)
		}
		return nil
	})
}

func (s *S) pageQuery(ctx context.Context, where string, args []any, page, pageSize int) ([]api.Feedback, int64, error) {
	countRows, err := s.db.Query(ctx, countFeedbacksSQL+where, args...)
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if countRows.Next() {
		if err := countRows.Scan(&total); err != nil {
			_ = countRows.Close()
			return nil, 0, err
		}
	}
	if err := countRows.Err(); err != nil {
		_ = countRows.Close()
		return nil, 0, err
	}
	_ = countRows.Close()

	offset := (page - 1) * pageSize
	listSQL := selectFeedbacksSQL + where + ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`
	listArgs := append(append([]any{}, args...), pageSize, offset)
	rows, err := s.db.Query(ctx, listSQL, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()

	items := []api.Feedback{}
	for rows.Next() {
		fb, err := scanFeedback(rows)
		if err != nil {
			return nil, 0, err
		}
		items = append(items, fb)
	}
	return items, total, rows.Err()
}

func getInTx(ctx context.Context, txn tx.Tx, id string) (api.Feedback, bool, error) {
	rows, err := txn.Query(ctx, getFeedbackSQL, id)
	if err != nil {
		return api.Feedback{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.Feedback{}, false, err
		}
		return api.Feedback{}, false, nil
	}
	fb, err := scanFeedback(rows)
	if err != nil {
		return api.Feedback{}, false, err
	}
	return fb, true, nil
}

func classifyZeroRowWrite(ctx context.Context, txn tx.Tx, id string, expectedRevision int64) error {
	rows, err := txn.Query(ctx, `SELECT revision FROM user_feedbacks WHERE id = ?`, id)
	if err != nil {
		return err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return err
		}
		return api.ErrNotFound
	}
	var current int64
	if err := rows.Scan(&current); err != nil {
		return err
	}
	_ = expectedRevision
	return api.ErrConflict
}

func scanFeedback(rows tx.Rows) (api.Feedback, error) {
	var (
		fb            api.Feedback
		repliedAtRaw  sqldb.NullString
		archivedAtRaw sqldb.NullString
		createdAtRaw  string
		updatedAtRaw  string
	)
	if err := rows.Scan(
		&fb.ID, &fb.UserID, &fb.Category, &fb.Title, &fb.Content, &fb.Status,
		&fb.AdminReply, &fb.RepliedBy, &repliedAtRaw, &archivedAtRaw,
		&fb.Revision, &createdAtRaw, &updatedAtRaw,
	); err != nil {
		return api.Feedback{}, err
	}
	var err error
	if fb.CreatedAt, err = sqldb.ParseTimeText(createdAtRaw); err != nil {
		return api.Feedback{}, err
	}
	if fb.UpdatedAt, err = sqldb.ParseTimeText(updatedAtRaw); err != nil {
		return api.Feedback{}, err
	}
	if repliedAtRaw.Valid && repliedAtRaw.String != "" {
		t, err := sqldb.ParseTimeText(repliedAtRaw.String)
		if err != nil {
			return api.Feedback{}, err
		}
		fb.RepliedAt = &t
	}
	if archivedAtRaw.Valid && archivedAtRaw.String != "" {
		t, err := sqldb.ParseTimeText(archivedAtRaw.String)
		if err != nil {
			return api.Feedback{}, err
		}
		fb.ArchivedAt = &t
	}
	return fb, nil
}

func buildWhere(keyword, status, category, userID string) (string, []any) {
	var clauses []string
	var args []any
	if status = strings.TrimSpace(status); status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, status)
	}
	if category = strings.TrimSpace(category); category != "" {
		clauses = append(clauses, "category = ?")
		args = append(args, category)
	}
	if userID = strings.TrimSpace(userID); userID != "" {
		clauses = append(clauses, "user_id = ?")
		args = append(args, userID)
	}
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		pattern := "%" + sqldb.EscapeLike(keyword) + "%"
		clauses = append(clauses, "(title LIKE ? ESCAPE '\\' OR content LIKE ? ESCAPE '\\')")
		args = append(args, pattern, pattern)
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func nilTimePtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return sqldb.NullableTime(*t)
}

const (
	insertFeedbackSQL = `INSERT INTO user_feedbacks
		(id, user_id, category, title, content, status, admin_reply, replied_by, replied_at, archived_at, revision, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	getFeedbackSQL = `SELECT id, user_id, category, title, content, status, admin_reply, replied_by, replied_at, archived_at,
		revision, created_at, updated_at FROM user_feedbacks WHERE id = ?`

	selectFeedbacksSQL = `SELECT id, user_id, category, title, content, status, admin_reply, replied_by, replied_at, archived_at,
		revision, created_at, updated_at FROM user_feedbacks`

	countFeedbacksSQL = `SELECT COUNT(*) FROM user_feedbacks`

	updateFeedbackSQL = `UPDATE user_feedbacks
		SET status = ?, admin_reply = ?, replied_by = ?, replied_at = ?, archived_at = ?, revision = ?, updated_at = ?
		WHERE id = ? AND revision = ?`

	archiveFeedbackSQL = `UPDATE user_feedbacks
		SET status = 'archived', archived_at = ?, updated_at = ?, revision = revision + 1
		WHERE id = ? AND status <> 'archived' AND revision = ?`

	deleteFeedbackSQL = `DELETE FROM user_feedbacks WHERE id = ?`
)
