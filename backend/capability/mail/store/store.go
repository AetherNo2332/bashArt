// Package store is the SQL persistence adapter of capability/mail. It owns the
// only write paths to email_logs (append one delivery row, purge rows older
// than the retention cutoff) and the single mail_config row, and speaks a
// narrow DB port so the SQL logic is testable without a live database.
package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"bashart/backend/capability/mail/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Deps is the store's complete dependency statement.
type Deps struct {
	DB tx.DB
}

// S is the mail store.
type S struct {
	db tx.DB
}

// ErrMissingDB is returned when the store is built without a database port.
var ErrMissingDB = errors.New("mail/store: Deps.DB is required")

// New validates the port. The dialect is frozen by sqldb.Open on the injected
// handle; the store no longer carries or validates a dialect itself.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	return &S{db: deps.DB}, nil
}

// configRowID is the fixed primary key of the single mail_config row.
const configRowID = "single"

// LogDelivery appends one delivery-log row.
func (s *S) LogDelivery(ctx context.Context, entry api.EmailLog) error {
	_, err := s.db.Exec(ctx, insertSQL,
		entry.ID, entry.UserID, entry.ToAddress, entry.Template, entry.Subject,
		entry.Status, entry.Error, entry.Purpose, entry.Stage, entry.Reason,
		entry.DurationMS, entry.SMTPHost, timestamp(entry.CreatedAt))
	return err
}

// PurgeLogs deletes delivery-log rows older than before and returns the count.
func (s *S) PurgeLogs(ctx context.Context, before time.Time) (int64, error) {
	return s.db.Exec(ctx, purgeSQL, timestamp(before))
}

// GetConfig reads the persisted admin mail transport config. ok=false means no
// row has been saved yet: an absence is data, not a failure.
func (s *S) GetConfig(ctx context.Context) (api.ConfigRow, bool, error) {
	rows, err := s.db.Query(ctx, getConfigSQL, configRowID)
	if err != nil {
		return api.ConfigRow{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.ConfigRow{}, false, nil
	}
	var enabled int64
	var portInt int
	var revision int64
	var host, username, password, encryption, fromEmail, fromName, updatedBy, created, updated string
	if err := rows.Scan(&enabled, &host, &portInt, &username, &password, &encryption,
		&fromEmail, &fromName, &updatedBy, &revision, &created, &updated); err != nil {
		return api.ConfigRow{}, false, err
	}
	createdAt, err := parseTimestamp(created)
	if err != nil {
		return api.ConfigRow{}, false, err
	}
	updatedAt, err := parseTimestamp(updated)
	if err != nil {
		return api.ConfigRow{}, false, err
	}
	row := api.ConfigRow{
		Enabled:    enabled != 0,
		Host:       host,
		Port:       portInt,
		Username:   username,
		Password:   password,
		Encryption: encryption,
		FromEmail:  fromEmail,
		FromName:   fromName,
		UpdatedBy:  updatedBy,
		Revision:   revision,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}
	return row, true, rows.Err()
}

// SaveConfig upserts the single admin config row. The revision is persisted
// verbatim: the capability root owns the create-vs-update increment decision.
func (s *S) SaveConfig(ctx context.Context, row api.ConfigRow) error {
	_, err := s.db.Exec(ctx, upsertConfigSQL,
		configRowID, boolInt(row.Enabled), row.Host, row.Port, row.Username, row.Password,
		row.Encryption, row.FromEmail, row.FromName, row.UpdatedBy, row.Revision,
		timestamp(row.CreatedAt), timestamp(row.UpdatedAt))
	return err
}

// ListLogs applies the admin filter, pagination and ordering, and returns the
// matching rows plus the total count before pagination.
func (s *S) ListLogs(ctx context.Context, query api.EmailLogQuery) ([]api.EmailLog, int64, error) {
	page, pageSize := clampPage(query.Page, query.PageSize)
	where, args := logWhere(query)
	whereClause := ""
	if len(where) > 0 {
		whereClause = "WHERE " + strings.Join(where, " AND ")
	}

	countRows, err := s.db.Query(ctx, countLogsSQL+whereClause, args...)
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
	listArgs := append(append([]any{}, args...), pageSize, offset)
	listRows, err := s.db.Query(ctx, listLogsSQL+whereClause+listOrder, listArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer listRows.Close()

	out := make([]api.EmailLog, 0, pageSize)
	for listRows.Next() {
		entry, err := scanLog(listRows)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, entry)
	}
	if err := listRows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// LogStats counts rows grouped by status within the since window.
func (s *S) LogStats(ctx context.Context, since time.Time) (map[string]int64, error) {
	rows, err := s.db.Query(ctx, statsSQL, timestamp(since))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int64{}
	for rows.Next() {
		var status string
		var count int64
		if err := rows.Scan(&status, &count); err != nil {
			return nil, err
		}
		out[status] = count
	}
	return out, rows.Err()
}

func logWhere(query api.EmailLogQuery) (where []string, args []any) {
	if keyword := strings.TrimSpace(query.Keyword); keyword != "" {
		like := "%" + sqldb.EscapeLike(keyword) + "%"
		where = append(where, `(to_address LIKE ? ESCAPE '\' OR subject LIKE ? ESCAPE '\' OR user_id LIKE ? ESCAPE '\')`)
		args = append(args, like, like, like)
	}
	if query.Purpose != "" {
		where = append(where, "purpose = ?")
		args = append(args, query.Purpose)
	}
	if query.Status != "" {
		where = append(where, "status = ?")
		args = append(args, query.Status)
	}
	if !query.From.IsZero() {
		where = append(where, "created_at >= ?")
		args = append(args, timestamp(query.From))
	}
	if !query.To.IsZero() {
		where = append(where, "created_at <= ?")
		args = append(args, timestamp(query.To))
	}
	return where, args
}

func clampPage(page, pageSize int) (int, int) {
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = 20
	}
	if pageSize > 100 {
		pageSize = 100
	}
	return page, pageSize
}

// boolInt encodes a boolean for the INTEGER-affinity enabled column. The DDL
// declares INTEGER rather than BOOLEAN, so the bound value stays a 1/0 integer
// on both dialects (a native bool would not bind into a PostgreSQL INTEGER
// column); this local encoder preserves that on-disk invariant.
func boolInt(value bool) int64 {
	if value {
		return 1
	}
	return 0
}

func scanLog(rows Rows) (api.EmailLog, error) {
	var entry api.EmailLog
	var created string
	if err := rows.Scan(&entry.ID, &entry.UserID, &entry.ToAddress, &entry.Template, &entry.Subject,
		&entry.Status, &entry.Error, &entry.Purpose, &entry.Stage, &entry.Reason,
		&entry.DurationMS, &entry.SMTPHost, &created); err != nil {
		return api.EmailLog{}, err
	}
	createdAt, err := parseTimestamp(created)
	if err != nil {
		return api.EmailLog{}, err
	}
	entry.CreatedAt = createdAt
	return entry, nil
}

const (
	insertSQL = `INSERT INTO email_logs
	(id, user_id, to_address, template, subject, status, error, purpose, stage, reason, duration_ms, smtp_host, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	purgeSQL = `DELETE FROM email_logs WHERE created_at < ?`

	getConfigSQL = `SELECT enabled, host, port, username, password, encryption, from_email, from_name, updated_by, revision, created_at, updated_at
	FROM mail_config WHERE id = ?`

	upsertConfigSQL = `INSERT INTO mail_config
	(id, enabled, host, port, username, password, encryption, from_email, from_name, updated_by, revision, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (id) DO UPDATE SET
		enabled = excluded.enabled,
		host = excluded.host,
		port = excluded.port,
		username = excluded.username,
		password = excluded.password,
		encryption = excluded.encryption,
		from_email = excluded.from_email,
		from_name = excluded.from_name,
		updated_by = excluded.updated_by,
		revision = excluded.revision,
		created_at = excluded.created_at,
		updated_at = excluded.updated_at`

	countLogsSQL = `SELECT COUNT(*) FROM email_logs `

	listLogsSQL = `SELECT id, user_id, to_address, template, subject, status, error, purpose, stage, reason, duration_ms, smtp_host, created_at
	FROM email_logs `

	listOrder = ` ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?`

	statsSQL = `SELECT status, COUNT(*) FROM email_logs WHERE created_at >= ? GROUP BY status`
)

// timestampLayout is fixed width (UTC, millisecond precision) so lexicographic
// order equals chronological order and the created_at cutoff comparison in SQL
// is exact. The write formatter is retained locally because this fixed-width
// millisecond layout is the on-disk invariant the cutoff comparison and
// ordering depend on; reads go through the shared sqldb.ParseTimeText codec,
// which already accepts this fixed-width three-digit variant.
const timestampLayout = "2006-01-02T15:04:05.000Z"

func timestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timestampLayout)
}

func parseTimestamp(value string) (time.Time, error) {
	return sqldb.ParseTimeText(value)
}
