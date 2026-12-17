// Package operations is the Go platform operation journal for the Node Agent
// worker tool path (B02 section 3.2). It owns one invariant: a business tool
// effect is attempted at most once per (owner_user_id, idem_key), with the
// intent durably recorded before the provider is called and the real business
// result recorded afterwards.
//
// The journal stores no approval credential, token, channel secret or raw
// provider payload beyond the business tool result. It never calls a business
// provider; the caller performs the provider call between Begin and
// Complete/Fail. Database/sql adaptation stays in operations/store.
package operations

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Operation statuses. A row starts at intent and only moves to one terminal
// status; a terminal row is never overwritten.
const (
	StatusIntent    = "intent"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
)

// Classified journal failures.
var (
	ErrInvalid             = errors.New("agentgateway/operations: invalid operation record")
	ErrIdempotencyConflict = errors.New("agentgateway/operations: idempotency key was reused with a different request")
	ErrMissingDB           = errors.New("agentgateway/operations: Deps.DB is required")
	ErrUnsupportedDialect  = errors.New("agentgateway/operations: unsupported SQL dialect")
)

// Dialect selects portable SQL placeholder rules. It aliases the shared pure
// foundation/sqltext vocabulary; Postgres uses $n binds, SQLite keeps ?.
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Intent is the trusted binding of one operation, written before any business
// provider call. RequestDigest covers the full request binding, not just args.
type Intent struct {
	OwnerUserID   string
	IdemKey       string
	RunID         string
	OperationID   string
	ToolName      string
	ToolVersion   int
	RequestDigest string
	ScopeJSON     string
}

// Entry is one durable journal row. ResultJSON is the stored business tool
// result; ErrorJSON is the classified tool error for a failed operation.
type Entry struct {
	OwnerUserID   string
	IdemKey       string
	RunID         string
	OperationID   string
	ToolName      string
	ToolVersion   int
	RequestDigest string
	ScopeJSON     string
	Status        string
	ResultJSON    string
	ErrorJSON     string
	CreatedAt     time.Time
	UpdatedAt     time.Time
}

// Deps is the complete dependency statement of the journal.
type Deps struct {
	DB      tx.DB
	Dialect Dialect
	Now     func() time.Time
}

// T is the immutable operation journal.
type T struct {
	db      tx.DB
	dialect Dialect
	now     func() time.Time
}

// New validates the dependency statement and returns the journal. The only
// constructor; the dialect defaults to postgres and Now defaults to time.Now.
func New(deps Deps) (*T, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, ErrUnsupportedDialect
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &T{db: deps.DB, dialect: dialect, now: now}, nil
}

// Begin atomically records the intent for one operation if no row exists yet,
// and returns the existing row otherwise. It reports created=true only for the
// caller that inserted the intent. An existing row for the same
// (owner_user_id, idem_key) must bind the exact same request; a different
// request returns ErrIdempotencyConflict and never changes the stored row. A
// caller that gets created=false must not call the provider: an intent may
// already have committed a side effect and a terminal row already has its
// real result.
func (t *T) Begin(ctx context.Context, intent Intent) (Entry, bool, error) {
	if t == nil || t.db == nil {
		return Entry{}, false, ErrMissingDB
	}
	if err := validateIntent(intent); err != nil {
		return Entry{}, false, err
	}
	now := t.now().UTC()
	entry := Entry{}
	created := false
	err := t.db.Atomic(ctx, func(txn tx.Tx) error {
		rows, execErr := txn.Exec(ctx, t.sql(insertOperationSQL),
			intent.OwnerUserID, intent.IdemKey, intent.RunID, intent.OperationID,
			intent.ToolName, intent.ToolVersion, intent.RequestDigest, intent.ScopeJSON,
			StatusIntent, "", "", timestamp(now), timestamp(now),
		)
		if execErr != nil {
			return execErr
		}
		if rows == 1 {
			created = true
			entry = Entry{
				OwnerUserID: intent.OwnerUserID, IdemKey: intent.IdemKey,
				RunID: intent.RunID, OperationID: intent.OperationID,
				ToolName: intent.ToolName, ToolVersion: intent.ToolVersion,
				RequestDigest: intent.RequestDigest, ScopeJSON: intent.ScopeJSON,
				Status: StatusIntent, CreatedAt: now, UpdatedAt: now,
			}
			return nil
		}
		existing, ok, readErr := getEntry(ctx, txn, t.sql(selectOperationSQL), intent.OwnerUserID, intent.IdemKey)
		if readErr != nil {
			return readErr
		}
		if !ok {
			return ErrInvalid
		}
		if !sameIntent(existing, intent) {
			return ErrIdempotencyConflict
		}
		entry = existing
		return nil
	})
	if err != nil {
		return Entry{}, false, err
	}
	return entry, created, nil
}

// Complete records the real business result for an intent. It is idempotent:
// completing an already succeeded row with the same binding returns that row
// unchanged; a terminal row is never overwritten. The expected digest and the
// row binding must match the intent, otherwise ErrIdempotencyConflict or
// ErrInvalid is returned.
func (t *T) Complete(ctx context.Context, ownerUserID, idemKey, requestDigest, resultJSON string) (Entry, error) {
	if t == nil || t.db == nil {
		return Entry{}, ErrMissingDB
	}
	if strings.TrimSpace(ownerUserID) == "" || strings.TrimSpace(idemKey) == "" ||
		strings.TrimSpace(requestDigest) == "" || strings.TrimSpace(resultJSON) == "" || !json.Valid([]byte(resultJSON)) {
		return Entry{}, ErrInvalid
	}
	return t.finish(ctx, ownerUserID, idemKey, requestDigest, StatusSucceeded, resultJSON, "")
}

// Fail records the real business failure result for an intent. It follows the
// same idempotency and no-overwrite rules as Complete.
func (t *T) Fail(ctx context.Context, ownerUserID, idemKey, requestDigest, resultJSON, errorJSON string) (Entry, error) {
	if t == nil || t.db == nil {
		return Entry{}, ErrMissingDB
	}
	if strings.TrimSpace(ownerUserID) == "" || strings.TrimSpace(idemKey) == "" ||
		strings.TrimSpace(requestDigest) == "" || strings.TrimSpace(resultJSON) == "" || !json.Valid([]byte(resultJSON)) {
		return Entry{}, ErrInvalid
	}
	if errorJSON != "" && !json.Valid([]byte(errorJSON)) {
		return Entry{}, ErrInvalid
	}
	return t.finish(ctx, ownerUserID, idemKey, requestDigest, StatusFailed, resultJSON, errorJSON)
}

func (t *T) finish(ctx context.Context, ownerUserID, idemKey, requestDigest, status, resultJSON, errorJSON string) (Entry, error) {
	now := t.now().UTC()
	entry := Entry{}
	err := t.db.Atomic(ctx, func(txn tx.Tx) error {
		_, execErr := txn.Exec(ctx, t.sql(updateOperationSQL),
			status, resultJSON, errorJSON, timestamp(now),
			ownerUserID, idemKey, requestDigest, StatusIntent,
		)
		if execErr != nil {
			return execErr
		}
		existing, ok, readErr := getEntry(ctx, txn, t.sql(selectOperationSQL), ownerUserID, idemKey)
		if readErr != nil {
			return readErr
		}
		if !ok {
			return ErrInvalid
		}
		if existing.RequestDigest != requestDigest {
			return ErrIdempotencyConflict
		}
		entry = existing
		return nil
	})
	if err != nil {
		return Entry{}, err
	}
	return entry, nil
}

// Get returns one stored operation by owner and idempotency key. A missing row
// is (Entry{}, false, nil); another owner's row is never visible.
func (t *T) Get(ctx context.Context, ownerUserID, idemKey string) (Entry, bool, error) {
	if t == nil || t.db == nil {
		return Entry{}, false, ErrMissingDB
	}
	if strings.TrimSpace(ownerUserID) == "" || strings.TrimSpace(idemKey) == "" {
		return Entry{}, false, ErrInvalid
	}
	return getEntry(ctx, t.db, t.sql(selectOperationSQL), ownerUserID, idemKey)
}

// querier is the read half shared by tx.DB and tx.Tx.
type querier interface {
	Query(ctx context.Context, statement string, args ...any) (tx.Rows, error)
}

func getEntry(ctx context.Context, q querier, statement, ownerUserID, idemKey string) (Entry, bool, error) {
	rows, err := q.Query(ctx, statement, ownerUserID, idemKey)
	if err != nil {
		return Entry{}, false, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return Entry{}, false, err
		}
		return Entry{}, false, nil
	}
	var (
		entry                Entry
		createdAt, updatedAt string
	)
	if err := rows.Scan(
		&entry.OwnerUserID, &entry.IdemKey, &entry.RunID, &entry.OperationID,
		&entry.ToolName, &entry.ToolVersion, &entry.RequestDigest, &entry.ScopeJSON,
		&entry.Status, &entry.ResultJSON, &entry.ErrorJSON, &createdAt, &updatedAt,
	); err != nil {
		return Entry{}, false, err
	}
	if err := rows.Err(); err != nil {
		return Entry{}, false, err
	}
	created, err := time.Parse(timestampLayout, createdAt)
	if err != nil {
		return Entry{}, false, err
	}
	updated, err := time.Parse(timestampLayout, updatedAt)
	if err != nil {
		return Entry{}, false, err
	}
	entry.CreatedAt, entry.UpdatedAt = created.UTC(), updated.UTC()
	return entry, true, nil
}

func validateIntent(intent Intent) error {
	if strings.TrimSpace(intent.OwnerUserID) == "" || strings.TrimSpace(intent.IdemKey) == "" ||
		strings.TrimSpace(intent.RunID) == "" || strings.TrimSpace(intent.OperationID) == "" ||
		strings.TrimSpace(intent.ToolName) == "" || intent.ToolVersion < 1 ||
		strings.TrimSpace(intent.RequestDigest) == "" || strings.TrimSpace(intent.ScopeJSON) == "" ||
		!json.Valid([]byte(intent.ScopeJSON)) {
		return ErrInvalid
	}
	return nil
}

func sameIntent(existing Entry, intent Intent) bool {
	return existing.RunID == intent.RunID && existing.OperationID == intent.OperationID &&
		existing.ToolName == intent.ToolName && existing.ToolVersion == intent.ToolVersion &&
		existing.RequestDigest == intent.RequestDigest && existing.ScopeJSON == intent.ScopeJSON
}

func (t *T) sql(statement string) string { return sqltext.Rebind(statement, string(t.dialect)) }

const (
	insertOperationSQL = `INSERT INTO agent_platform_operations
	(owner_user_id, idem_key, run_id, operation_id, tool_name, tool_version, request_digest, scope_json, status, result_json, error_json, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (owner_user_id, idem_key) DO NOTHING`

	selectOperationSQL = `SELECT owner_user_id, idem_key, run_id, operation_id, tool_name, tool_version, request_digest, scope_json, status, result_json, error_json, created_at, updated_at
	FROM agent_platform_operations
	WHERE owner_user_id = ? AND idem_key = ?`

	updateOperationSQL = `UPDATE agent_platform_operations
	SET status = ?, result_json = ?, error_json = ?, updated_at = ?
	WHERE owner_user_id = ? AND idem_key = ? AND request_digest = ? AND status = ?`
)

// timestampLayout is fixed width (always nine fractional digits) so stored
// text sorts by instant. It matches the other capability stores.
const timestampLayout = "2006-01-02T15:04:05.000000000Z07:00"

func timestamp(at time.Time) string { return at.UTC().Format(timestampLayout) }
