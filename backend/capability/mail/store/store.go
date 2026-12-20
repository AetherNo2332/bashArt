// Package store is the SQL persistence adapter of capability/mail. It owns the
// only write paths to email_logs (append one delivery row, purge rows older
// than the retention cutoff) and the single mail_config row, and speaks a
// narrow DB port so the SQL logic is testable without a live database.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/mail/api"
	"bashart/backend/foundation/credential"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Deps is the store's complete dependency statement.
type Deps struct {
	DB tx.DB
	// Key is the AES-256 credential key that seals mail_config.password at
	// rest. An empty key is allowed at construction so callers that never
	// touch a credential (and legacy test fixtures) keep building; every
	// credential read or write then fails closed with ErrCredentialKey.
	Key []byte
}

// S is the mail store.
type S struct {
	db  tx.DB
	key []byte
}

var (
	// ErrMissingDB is returned when the store is built without a database port.
	ErrMissingDB = errors.New("mail/store: Deps.DB is required")
	// ErrInvalidKey is returned when Deps.Key is present but not 32 bytes.
	ErrInvalidKey = errors.New("mail/store: Deps.Key must be 32 bytes")
	// ErrCredentialKey is returned when a stored or submitted password needs
	// the credential key but the store was built without one.
	ErrCredentialKey = errors.New("mail/store: credential key is not configured")
)

// passwordAssociation binds a sealed password to the mail_config.password column
// as GCM associated data, so a token copied from another field cannot open here.
const passwordAssociation = "bashart/mail/mail_config/password"

// New validates the port. The dialect is frozen by sqldb.Open on the injected
// handle; the store no longer carries or validates a dialect itself.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	if len(deps.Key) != 0 && len(deps.Key) != credential.KeySize {
		return nil, ErrInvalidKey
	}
	var key []byte
	if len(deps.Key) != 0 {
		key = append([]byte(nil), deps.Key...)
	}
	return &S{db: deps.DB, key: key}, nil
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
// row has been saved yet: an absence is data, not a failure. The stored
// password is decrypted into the in-memory row for the trusted caller only;
// a legacy plaintext password is sealed in place on first read so the column
// stops holding cleartext. Failure to decrypt, re-encrypt, or a missing key
// when a password is present fails closed.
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
	// Close the cursor before the legacy re-encryption write below: the write
	// must not wait on the connection the open rows still hold (SQLite pools
	// with one connection would deadlock).
	_ = rows.Close()
	if err := rows.Err(); err != nil {
		return api.ConfigRow{}, false, err
	}
	plainPassword, err := s.openPassword(ctx, password)
	if err != nil {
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
		Password:   plainPassword,
		Encryption: encryption,
		FromEmail:  fromEmail,
		FromName:   fromName,
		UpdatedBy:  updatedBy,
		Revision:   revision,
		CreatedAt:  createdAt,
		UpdatedAt:  updatedAt,
	}
	return row, true, nil
}

// SaveConfig upserts the single admin config row. The revision is persisted
// verbatim: the capability root owns the create-vs-update increment decision.
// The password is always sealed before it reaches the database; an empty
// password stays empty (unauthenticated relay / no credential stored).
func (s *S) SaveConfig(ctx context.Context, row api.ConfigRow) error {
	password, err := s.sealPassword(row.Password)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, upsertConfigSQL,
		configRowID, boolInt(row.Enabled), row.Host, row.Port, row.Username, password,
		row.Encryption, row.FromEmail, row.FromName, row.UpdatedBy, row.Revision,
		timestamp(row.CreatedAt), timestamp(row.UpdatedAt))
	return err
}

// sealPassword returns the database form of one plaintext password: empty stays
// empty, anything else is sealed with AES-256-GCM. A missing key fails closed
// rather than persisting plaintext.
func (s *S) sealPassword(plain string) (string, error) {
	if plain == "" {
		return "", nil
	}
	if len(s.key) == 0 {
		return "", ErrCredentialKey
	}
	sealed, err := credential.Seal(s.key, passwordAssociation, plain)
	if err != nil {
		return "", fmt.Errorf("mail/store: seal password: %w", err)
	}
	return sealed, nil
}

// openPassword turns the stored column value into the plaintext handed to the
// trusted caller. Sealed tokens must authenticate; a legacy plaintext value is
// re-encrypted with a compare-and-set UPDATE before it is returned. Ciphertext
// is never downgraded to plaintext and a plaintext value is never returned
// without a successful re-encryption write.
func (s *S) openPassword(ctx context.Context, stored string) (string, error) {
	if stored == "" {
		return "", nil
	}
	if len(s.key) == 0 {
		return "", ErrCredentialKey
	}
	if credential.IsSealed(stored) {
		plain, err := credential.Open(s.key, passwordAssociation, stored)
		if err != nil {
			return "", fmt.Errorf("mail/store: stored password cannot be decrypted: %w", err)
		}
		return plain, nil
	}
	sealed, err := credential.Seal(s.key, passwordAssociation, stored)
	if err != nil {
		return "", fmt.Errorf("mail/store: seal legacy password: %w", err)
	}
	if _, err := s.db.Exec(ctx, reencryptPasswordSQL, sealed, configRowID, stored); err != nil {
		return "", fmt.Errorf("mail/store: re-encrypt legacy password: %w", err)
	}
	return stored, nil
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

	// reencryptPasswordSQL replaces only the encoding of the same legacy value:
	// the WHERE clause keeps a concurrent admin save from being overwritten and
	// leaves revision/timestamps untouched (the stored setting did not change).
	reencryptPasswordSQL = `UPDATE mail_config SET password = ? WHERE id = ? AND password = ?`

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
