// Package store is the SQL persistence adapter of capability/feedback. It owns
// user_feedback. Drivers are registered by cmd/, never here: this package never
// opens a connection.
package store

import (
	"context"
	"encoding/json"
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

// S is the feedback store.
type S struct {
	db tx.DB
}

// ErrMissingDB is returned when the store is built without a database port.
var ErrMissingDB = errors.New("feedback/store: Deps.DB is required")

// New validates the port. The dialect is frozen by sqldb.Open on the injected
// handle; the store carries no dialect of its own.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	return &S{db: deps.DB}, nil
}

// querier is the shared read shape of tx.DB and tx.Tx, so one scan helper works
// both outside and inside a transaction.
type querier interface {
	Query(ctx context.Context, statement string, args ...any) (tx.Rows, error)
}

// Create inserts one feedback row.
func (s *S) Create(ctx context.Context, feedback api.Feedback) (api.Feedback, error) {
	attachments, err := encodeAttachments(feedback.AttachmentResourceIDs)
	if err != nil {
		return api.Feedback{}, err
	}
	if _, err := s.db.Exec(ctx, insertFeedbackSQL,
		feedback.ID, feedback.UserID, feedback.UserName, feedback.UserEmail,
		feedback.Title, feedback.Content, feedback.Contact, feedback.Kind,
		feedback.Status, feedback.AdminNote, feedback.Reply, nilTime(feedback.RepliedAt),
		feedback.HandledBy, nilTime(feedback.HandledAt),
		attachments, sqldb.TimeText(feedback.CreatedAt), sqldb.TimeText(feedback.UpdatedAt),
	); err != nil {
		return api.Feedback{}, err
	}
	return feedback, nil
}

// Get reads one feedback row. ok=false means no row exists.
func (s *S) Get(ctx context.Context, id string) (api.Feedback, bool, error) {
	return readOne(ctx, s.db, id)
}

// PageByUser returns one owner's page plus the total number of rows that owner
// wrote, newest first.
func (s *S) PageByUser(ctx context.Context, userID string, page, pageSize int) ([]api.Feedback, int64, error) {
	total, err := count(ctx, s.db, countByUserSQL, userID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, selectByUserSQL, userID, pageSize, offsetOf(page, pageSize))
	if err != nil {
		return nil, 0, err
	}
	items, err := scanAll(rows)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// Page returns one administrator page plus the total number of matching rows,
// newest first. Status, kind and the free-text keyword are optional filters.
func (s *S) Page(ctx context.Context, query api.AdminFeedbackQuery) ([]api.Feedback, int64, error) {
	where, args := adminWhere(query.Status, query.Kind, query.Keyword)
	total, err := count(ctx, s.db, countFeedbackSQL+where, args...)
	if err != nil {
		return nil, 0, err
	}
	listArgs := append(append([]any{}, args...), query.PageSize, offsetOf(query.Page, query.PageSize))
	rows, err := s.db.Query(ctx, selectFeedbackSQL+where+` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	items, err := scanAll(rows)
	if err != nil {
		return nil, 0, err
	}
	return items, total, nil
}

// UpdateHandling overwrites the mutable triage columns of one row and returns
// the stored row. A missing row is ErrNotFound.
func (s *S) UpdateHandling(ctx context.Context, update api.HandlingUpdate) (api.Feedback, error) {
	var stored api.Feedback
	err := s.db.Atomic(ctx, func(txn tx.Tx) error {
		affected, err := txn.Exec(ctx, updateHandlingSQL,
			update.Status, update.AdminNote, update.Reply, nilTime(update.RepliedAt),
			update.HandledBy, nilTime(&update.HandledAt), sqldb.TimeText(update.UpdatedAt), update.ID,
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrNotFound
		}
		row, ok, err := readOne(ctx, txn, update.ID)
		if err != nil {
			return err
		}
		if !ok {
			return api.ErrNotFound
		}
		stored = row
		return nil
	})
	if err != nil {
		return api.Feedback{}, err
	}
	return stored, nil
}

// Delete hard-deletes one row. A missing row is ErrNotFound. The row's
// attachment ids stop being referenced, so the delete arbitration in
// capability/assets no longer sees them; that is the intended semantics of an
// explicit administrator delete.
func (s *S) Delete(ctx context.Context, id string) error {
	affected, err := s.db.Exec(ctx, deleteFeedbackSQL, id)
	if err != nil {
		return err
	}
	if affected == 0 {
		return api.ErrNotFound
	}
	return nil
}

// ResourceReferenced reports whether any feedback row still lists resourceID as
// an attachment. The LIKE probe is a prefilter only: the JSON array is decoded
// and compared exactly, so a partial id match is never reported as a reference.
// A corrupt attachment column is an error, never "not referenced".
func (s *S) ResourceReferenced(ctx context.Context, resourceID string) (bool, error) {
	resourceID = strings.TrimSpace(resourceID)
	if resourceID == "" {
		return false, nil
	}
	rows, err := s.db.Query(ctx, selectAttachmentIDsSQL, "%"+sqldb.EscapeLike(resourceID)+"%")
	if err != nil {
		return false, err
	}
	defer rows.Close()
	for rows.Next() {
		var raw string
		if err := rows.Scan(&raw); err != nil {
			return false, err
		}
		ids, err := decodeAttachments(raw)
		if err != nil {
			return false, err
		}
		for _, id := range ids {
			if id == resourceID {
				return true, nil
			}
		}
	}
	return false, rows.Err()
}

// ---------------------------------------------------------------------------
// Read helpers
// ---------------------------------------------------------------------------

func readOne(ctx context.Context, q querier, id string) (api.Feedback, bool, error) {
	rows, err := q.Query(ctx, getFeedbackSQL, id)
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
	row, err := scanFeedback(rows)
	return row, err == nil, err
}

func scanAll(rows tx.Rows) ([]api.Feedback, error) {
	defer rows.Close()
	var items []api.Feedback
	for rows.Next() {
		row, err := scanFeedback(rows)
		if err != nil {
			return nil, err
		}
		items = append(items, row)
	}
	return items, rows.Err()
}

func count(ctx context.Context, q querier, statement string, args ...any) (int64, error) {
	rows, err := q.Query(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	var total int64
	if rows.Next() {
		if err := rows.Scan(&total); err != nil {
			return 0, err
		}
	}
	return total, rows.Err()
}

func scanFeedback(rows tx.Rows) (api.Feedback, error) {
	var (
		feedback       api.Feedback
		repliedAtRaw   sqldb.NullString
		handledAtRaw   sqldb.NullString
		attachmentsRaw string
		createdAt      string
		updatedAt      string
	)
	if err := rows.Scan(&feedback.ID, &feedback.UserID, &feedback.UserName, &feedback.UserEmail,
		&feedback.Title, &feedback.Content, &feedback.Contact,
		&feedback.Kind, &feedback.Status, &feedback.AdminNote, &feedback.Reply, &repliedAtRaw,
		&feedback.HandledBy, &handledAtRaw, &attachmentsRaw, &createdAt, &updatedAt); err != nil {
		return api.Feedback{}, err
	}
	var err error
	if feedback.CreatedAt, err = sqldb.ParseTimeText(createdAt); err != nil {
		return api.Feedback{}, err
	}
	if feedback.UpdatedAt, err = sqldb.ParseTimeText(updatedAt); err != nil {
		return api.Feedback{}, err
	}
	if feedback.RepliedAt, err = nullableTimeText(repliedAtRaw); err != nil {
		return api.Feedback{}, err
	}
	if feedback.HandledAt, err = nullableTimeText(handledAtRaw); err != nil {
		return api.Feedback{}, err
	}
	if feedback.AttachmentResourceIDs, err = decodeAttachments(attachmentsRaw); err != nil {
		return api.Feedback{}, err
	}
	return feedback, nil
}

// ---------------------------------------------------------------------------
// Query builders and statements
// ---------------------------------------------------------------------------

// adminWhere builds the administrator listing predicate. Every filter is
// optional and they combine with AND. The keyword arm matches title, content
// or contact through the shared escaped LIKE pattern; all three arms carry the
// same arg so the placeholders stay in lockstep.
func adminWhere(status, kind, keyword string) (string, []any) {
	var clauses []string
	var args []any
	if status = strings.TrimSpace(status); status != "" {
		clauses = append(clauses, "status = ?")
		args = append(args, status)
	}
	if kind = strings.TrimSpace(kind); kind != "" {
		clauses = append(clauses, "kind = ?")
		args = append(args, kind)
	}
	if keyword = strings.TrimSpace(keyword); keyword != "" {
		like := "%" + sqldb.EscapeLike(keyword) + "%"
		clauses = append(clauses, "(title LIKE ? ESCAPE '\\' OR content LIKE ? ESCAPE '\\' OR contact LIKE ? ESCAPE '\\')")
		args = append(args, like, like, like)
	}
	if len(clauses) == 0 {
		return "", args
	}
	return " WHERE " + strings.Join(clauses, " AND "), args
}

func offsetOf(page, pageSize int) int {
	if page < 1 {
		page = 1
	}
	return (page - 1) * pageSize
}

const feedbackColumns = `id, user_id, user_name, user_email, title, content, contact, kind, status,
	admin_note, reply, replied_at, handled_by, handled_at, attachment_resource_ids, created_at, updated_at`

const (
	insertFeedbackSQL = `INSERT INTO user_feedback
		(id, user_id, user_name, user_email, title, content, contact, kind, status, admin_note, reply, replied_at, handled_by, handled_at, attachment_resource_ids, created_at, updated_at)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	getFeedbackSQL = `SELECT ` + feedbackColumns + ` FROM user_feedback WHERE id = ?`

	selectByUserSQL = `SELECT ` + feedbackColumns + ` FROM user_feedback
		WHERE user_id = ? ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`

	countByUserSQL = `SELECT COUNT(*) FROM user_feedback WHERE user_id = ?`

	selectFeedbackSQL = `SELECT ` + feedbackColumns + ` FROM user_feedback`

	countFeedbackSQL = `SELECT COUNT(*) FROM user_feedback`

	updateHandlingSQL = `UPDATE user_feedback
		SET status = ?, admin_note = ?, reply = ?, replied_at = ?, handled_by = ?, handled_at = ?, updated_at = ?
		WHERE id = ?`

	deleteFeedbackSQL = `DELETE FROM user_feedback WHERE id = ?`

	selectAttachmentIDsSQL = `SELECT attachment_resource_ids FROM user_feedback
		WHERE attachment_resource_ids LIKE ? ESCAPE '\'`
)

// ---------------------------------------------------------------------------
// Value helpers
// ---------------------------------------------------------------------------

// encodeAttachments renders the attachment ids for the JSON text column. An
// empty list is stored as "[]" rather than SQL NULL, so the column's shape is
// constant.
func encodeAttachments(ids []string) (string, error) {
	if len(ids) == 0 {
		return "[]", nil
	}
	body, err := json.Marshal(ids)
	if err != nil {
		return "", err
	}
	return string(body), nil
}

// decodeAttachments reads the JSON text column back. An empty body and the
// literal "null" both mean "no attachment".
func decodeAttachments(raw string) ([]string, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" || raw == "null" {
		return nil, nil
	}
	var ids []string
	if err := json.Unmarshal([]byte(raw), &ids); err != nil {
		return nil, err
	}
	return ids, nil
}

// nilTime binds a nullable timestamp: nil stays SQL NULL; otherwise the text
// layout owned by sqldb.TimeText.
func nilTime(t *time.Time) any {
	if t == nil {
		return nil
	}
	return sqldb.TimeText(*t)
}

// nullableTimeText reads a nullable timestamp column back. A NULL column and an
// empty string both mean "no instant".
func nullableTimeText(raw sqldb.NullString) (*time.Time, error) {
	if !raw.Valid || strings.TrimSpace(raw.String) == "" {
		return nil, nil
	}
	parsed, err := sqldb.ParseTimeText(raw.String)
	if err != nil {
		return nil, err
	}
	return &parsed, nil
}
