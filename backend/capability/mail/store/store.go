// Package store is the SQL persistence adapter of capability/mail. It owns the
// only write paths to email_logs (append one delivery row, purge rows older
// than the retention cutoff) and the single mail_config row, and speaks a
// narrow DB port so the SQL logic is testable without a live database.
package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"

	"bashart/backend/capability/mail/api"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Dialect selects SQL placeholder and literal rules. It is the shared pure
// foundation/sqltext vocabulary, aliased here so this store's Deps surface keeps
// its package-local name.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Deps is the store's complete dependency statement.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
}

// S is the mail store.
type S struct {
	db      tx.DB
	dialect Dialect
}

// ErrMissingDB is returned when the store is built without a database port or
// with an unknown dialect.
var ErrMissingDB = errors.New("mail/store: Deps.DB is required")

// New validates the port and freezes the dialect.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, ErrMissingDB
	}
	return &S{db: deps.DB, dialect: dialect}, nil
}

// configRowID is the fixed primary key of the single mail_config row.
const configRowID = "single"

// LogDelivery appends one delivery-log row.
func (s *S) LogDelivery(ctx context.Context, entry api.EmailLog) error {
	_, err := s.db.Exec(ctx, sqltext.Rebind(insertSQL, string(s.dialect)),
		entry.ID, entry.UserID, entry.ToAddress, entry.Template, entry.Subject,
		entry.Status, entry.Error, entry.Purpose, entry.Stage, entry.Reason,
		entry.DurationMS, entry.SMTPHost, timestamp(entry.CreatedAt))
	return err
}

// PurgeLogs deletes delivery-log rows older than before and returns the count.
func (s *S) PurgeLogs(ctx context.Context, before time.Time) (int64, error) {
	return s.db.Exec(ctx, sqltext.Rebind(purgeSQL, string(s.dialect)), timestamp(before))
}

// GetConfig reads the persisted admin mail transport config. ok=false means no
// row has been saved yet: an absence is data, not a failure.
func (s *S) GetConfig(ctx context.Context) (api.ConfigRow, bool, error) {
	rows, err := s.db.Query(ctx, sqltext.Rebind(getConfigSQL, string(s.dialect)), configRowID)
	if err != nil {
		return api.ConfigRow{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.ConfigRow{}, false, nil
	}
	var enabled int64
	var portInt int
	var host, username, password, encryption, fromEmail, fromName, updatedBy, created, updated string
	if err := rows.Scan(&enabled, &host, &portInt, &username, &password, &encryption,
		&fromEmail, &fromName, &updatedBy, &created, &updated); err != nil {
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
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}
	return row, true, rows.Err()
}

// SaveConfig upserts the single admin config row.
func (s *S) SaveConfig(ctx context.Context, row api.ConfigRow) error {
	_, err := s.db.Exec(ctx, sqltext.Rebind(upsertConfigSQL, string(s.dialect)),
		configRowID, boolInt(row.Enabled), row.Host, row.Port, row.Username, row.Password,
		row.Encryption, row.FromEmail, row.FromName, row.UpdatedBy,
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

	countRows, err := s.db.Query(ctx, sqltext.Rebind(countLogsSQL, string(s.dialect))+whereClause, args...)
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
	listRows, err := s.db.Query(ctx, sqltext.Rebind(listLogsSQL, string(s.dialect))+whereClause+listOrder, listArgs...)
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
	rows, err := s.db.Query(ctx, sqltext.Rebind(statsSQL, string(s.dialect)), timestamp(since))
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
		like := "%" + keyword + "%"
		where = append(where, "(to_address LIKE ? OR subject LIKE ? OR user_id LIKE ?)")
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

	getConfigSQL = `SELECT enabled, host, port, username, password, encryption, from_email, from_name, updated_by, created_at, updated_at
	FROM mail_config WHERE id = ?`

	upsertConfigSQL = `INSERT INTO mail_config
	(id, enabled, host, port, username, password, encryption, from_email, from_name, updated_by, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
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
// is exact.
const timestampLayout = "2006-01-02T15:04:05.000Z"

func timestamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	return t.UTC().Format(timestampLayout)
}

func parseTimestamp(value string) (time.Time, error) {
	if value == "" {
		return time.Time{}, nil
	}
	parsed, err := time.Parse("2006-01-02T15:04:05.000Z", value)
	if err != nil {
		parsed, err = time.Parse(time.RFC3339Nano, value)
	}
	return parsed, err
}

// sqlDB adapts *sql.DB to the neutral store port. It is local by design:
// foundation may not import database/sql, so each store owns this small
// adapter (see backend/ARCHITECTURE.md). Drivers are registered by cmd/, never here.
type sqlDB struct{ conn *sql.DB }

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB) tx.DB { return &sqlDB{conn: conn} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

// Atomic runs fn inside one transaction: commit only when fn returns nil,
// rollback otherwise. Mail's own writes are single statements, but the port
// shape is the shared tx.DB so every capability store speaks one transaction
// vocabulary.
func (s *sqlDB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	txn, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&sqlTx{tx: txn}); err != nil {
		_ = txn.Rollback()
		return err
	}
	return txn.Commit()
}

// sqlTx is the transactional handle satisfied by *sql.Tx.
type sqlTx struct{ tx *sql.Tx }

func (s *sqlTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}

var (
	_ tx.Tx = (*sqlTx)(nil)
	_ tx.DB = (*sqlDB)(nil)
)
