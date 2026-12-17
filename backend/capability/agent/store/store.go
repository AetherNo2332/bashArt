package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Dialect selects placeholder numbering (SQLite "?" vs PostgreSQL "$N").
type Dialect = sqltext.Dialect

const (
	Postgres = sqltext.Postgres
	SQLite   = sqltext.SQLite
)

// Classified store failures.
var (
	ErrInvalid          = errors.New("agent/store: invalid input")
	ErrNotFound         = errors.New("agent/store: not found")
	ErrConflict         = errors.New("agent/store: conflict")
	ErrIdempotencyReuse = errors.New("agent/store: idempotency key reused with a different body")
	ErrQueuePaused      = errors.New("agent/store: queue paused")
	ErrApprovalPending  = errors.New("agent/store: approval pending")
	ErrApprovalDenied   = errors.New("agent/store: approval denied")
	ErrApprovalExpired  = errors.New("agent/store: approval expired")
	ErrApprovalMismatch = errors.New("agent/store: approval binding mismatch")
	ErrDuplicateEvent   = errors.New("agent/store: worker event id reused with different content")
	// ErrOwnerInactive means the trusted account gate refused a new send,
	// promotion, claim or run start. Nothing was written by that call.
	ErrOwnerInactive = errors.New("agent/store: owner is not active")
)

// OwnerGate is the trusted identity account-status gate for work-creating and
// work-claiming store operations. assembly adapts identity's live active-account
// decision into it; any error refuses. Cleanup deliberately does not consult
// this gate: a suspended account's deleted sessions must still be purged once
// their evidence is resolved.
type OwnerGate interface {
	CheckActiveOwner(ctx context.Context, userID string) error
}

// RunOccupancy is the Task-domain gate used by session cleanup. It reports
// whether the owner still has a non-terminal Task (control lease or model-step)
// bound to one run. assembly adapts capability/task's public InFlight read into
// it; the agent store never reads task or billing tables. An error means the
// occupancy is unknown and cleanup must keep the durable evidence.
type RunOccupancy interface {
	InFlightForRun(ctx context.Context, userID, runID string) (bool, error)
}

// Deps is the complete agent store dependency statement.
type Deps struct {
	DB           tx.DB
	Dialect      Dialect
	Now          func() time.Time
	NewID        func() (string, error)
	OwnerGate    OwnerGate
	RunOccupancy RunOccupancy
}

// S is the agent SQL store.
type S struct {
	db        tx.DB
	dialect   Dialect
	now       func() time.Time
	newID     func() (string, error)
	ownerGate OwnerGate
	occupancy RunOccupancy
}

// New validates the store dependencies.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, errors.New("agent/store: Deps.DB is required")
	}
	if deps.Now == nil || deps.NewID == nil {
		return nil, errors.New("agent/store: Now and NewID are required")
	}
	if deps.OwnerGate == nil || deps.RunOccupancy == nil {
		return nil, errors.New("agent/store: OwnerGate and RunOccupancy are required")
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, fmt.Errorf("agent/store: unsupported dialect %q", dialect)
	}
	return &S{db: deps.DB, dialect: dialect, now: deps.Now, newID: deps.NewID,
		ownerGate: deps.OwnerGate, occupancy: deps.RunOccupancy}, nil
}

func (s *S) sql(statement string) string {
	return sqltext.Rebind(statement, string(s.dialect))
}

// requireActiveOwner is the one trusted account gate for new work. The gate is
// injected from identity by assembly; every error refuses and nothing is written.
func (s *S) requireActiveOwner(ctx context.Context, userID string) error {
	if err := s.ownerGate.CheckActiveOwner(ctx, userID); err != nil {
		return fmt.Errorf("%w: %v", ErrOwnerInactive, err)
	}
	return nil
}

func (s *S) nowUTC() time.Time { return s.now().UTC() }

func stamp(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	// Fixed-width UTC timestamps sort lexicographically in the same order as
	// time, which keyset cursors and ORDER BY updated_at rely on.
	return t.UTC().Format("2006-01-02T15:04:05.000000000Z")
}

func parseStamp(raw string) (time.Time, error) {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}

func parseNullableStamp(ns sql.NullString) (*time.Time, error) {
	if !ns.Valid || strings.TrimSpace(ns.String) == "" {
		return nil, nil
	}
	t, err := parseStamp(ns.String)
	if err != nil {
		return nil, err
	}
	return &t, nil
}

func isoPtr(t *time.Time) any {
	if t == nil {
		return nil
	}
	return stamp(*t)
}

func truth(b bool) int {
	if b {
		return 1
	}
	return 0
}

// WrapSQL adapts a standard library connection pool to the neutral store port.
// The adapter is local by design (foundation may not import database/sql).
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

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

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

type sqlTx struct{ tx *sql.Tx }

func (s *sqlTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	result, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return result.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}

var (
	_ tx.Tx = (*sqlTx)(nil)
	_ tx.DB = (*sqlDB)(nil)
)
