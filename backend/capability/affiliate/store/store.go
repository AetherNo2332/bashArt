// Package store is the SQL persistence adapter of capability/affiliate. It
// owns affiliate_profiles, affiliate_bindings and affiliate_commissions and
// speaks the neutral foundation/tx DB port. It never touches credit_accounts
// or credit_ledger_entries: commission credits go through billing's public
// contract. Concurrency safety comes from the schema's unique indexes
// (affiliate_bindings.referred_user_id, affiliate_commissions.reference_key)
// and the transaction of Bind; never from a process mutex.
package store

import (
	"context"
	"database/sql"
	"errors"
	"math/big"
	"strings"
	"time"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/foundation/sqltext"
	"bashart/backend/foundation/tx"
)

// Dialect selects SQL placeholder and boolean rules. It is the shared
// foundation/sqltext vocabulary, not a local copy.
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
	// Now is the injected wall clock; a nil clock is refused by New.
	Now func() time.Time
}

// S is the affiliate store.
type S struct {
	db      tx.DB
	dialect Dialect
	now     func() time.Time
}

var (
	// ErrMissingDB is returned when the store is built without a database port.
	ErrMissingDB = errors.New("affiliate/store: Deps.DB is required")
	// ErrMissingClock is returned when the store is built without a clock.
	ErrMissingClock = errors.New("affiliate/store: Deps.Now is required")
	// ErrUnknownDialect is returned for a dialect the store cannot speak.
	ErrUnknownDialect = errors.New("affiliate/store: Deps.Dialect must be postgres or sqlite")
)

// New validates the ports and freezes the dialect.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	if deps.Now == nil {
		return nil, ErrMissingClock
	}
	dialect := deps.Dialect
	if dialect == "" {
		dialect = Postgres
	}
	if dialect != Postgres && dialect != SQLite {
		return nil, ErrUnknownDialect
	}
	return &S{db: deps.DB, dialect: dialect, now: deps.Now}, nil
}

func (s *S) sql(statement string) string { return sqltext.Rebind(statement, string(s.dialect)) }

// Lookup resolves a normalized affiliate code to its owner and per-promoter
// commission override; a missing code is the zero result and no error.
func (s *S) Lookup(ctx context.Context, code string) (string, int64, error) {
	rows, err := s.db.Query(ctx, s.sql(selectProfileSQL), code)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return "", 0, err
		}
		return "", 0, nil
	}
	var userID string
	var bps int64
	if err := rows.Scan(&userID, &bps); err != nil {
		return "", 0, err
	}
	return userID, bps, rows.Err()
}

// Bind records referredUserID under the code's owner at the given time. The
// unique referred_user_id index makes a concurrent second bind a no-op
// (bound=false); an unknown code returns the empty owner and bound=false.
func (s *S) Bind(ctx context.Context, code, referredUserID string, at time.Time) (string, bool, error) {
	var promoter string
	var bound bool
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		rows, err := tx.Query(ctx, s.sql(selectProfileSQL), code)
		if err != nil {
			return err
		}
		found := rows.Next()
		if found {
			if scanErr := rows.Scan(&promoter, new(int64)); scanErr != nil {
				rows.Close()
				return scanErr
			}
		}
		if err := rows.Err(); err != nil {
			rows.Close()
			return err
		}
		rows.Close()
		if !found {
			return nil
		}
		affected, err := tx.Exec(ctx, s.sql(insertBindingSQL),
			promoter+"-"+referredUserID, promoter, referredUserID, timeText(at))
		if err != nil {
			return err
		}
		bound = affected > 0
		return nil
	})
	if err != nil {
		return "", false, err
	}
	return promoter, bound, nil
}

// Binding returns the promoter bound to referredUserID and that promoter's
// commission override. An unbound user is the zero result and no error.
func (s *S) Binding(ctx context.Context, referredUserID string) (string, int64, error) {
	rows, err := s.db.Query(ctx, s.sql(selectBindingSQL), referredUserID)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return "", 0, err
		}
		return "", 0, nil
	}
	var promoter string
	var bps int64
	if err := rows.Scan(&promoter, &bps); err != nil {
		return "", 0, err
	}
	return promoter, bps, rows.Err()
}

// ProfileByUserID resolves the user's promoter code and per-promoter override.
// A user with no profile is the zero result and no error.
func (s *S) ProfileByUserID(ctx context.Context, userID string) (string, int64, error) {
	rows, err := s.db.Query(ctx, s.sql(selectProfileByUserSQL), userID)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return "", 0, err
		}
		return "", 0, nil
	}
	var code string
	var bps int64
	if err := rows.Scan(&code, &bps); err != nil {
		return "", 0, err
	}
	return code, bps, rows.Err()
}

// Stats aggregates the referral activity under referrerID: the number of bound
// invitees, the number of invitees with at least one commission row, the
// commission row count and the summed commission amount.
func (s *S) Stats(ctx context.Context, referrerID string) (api.ReferralStats, error) {
	stats := api.ReferralStats{}
	referred, err := s.countOne(ctx, countBindingsByReferrerSQL, referrerID)
	if err != nil {
		return stats, err
	}
	paid, err := s.countOne(ctx, countPaidInviteesSQL, referrerID)
	if err != nil {
		return stats, err
	}
	commissionCount, err := s.countOne(ctx, countCommissionsByReferrerSQL, referrerID)
	if err != nil {
		return stats, err
	}
	total, err := s.sumOne(ctx, sumCommissionAmountSQL, referrerID)
	if err != nil {
		return stats, err
	}
	stats.ReferredCount = referred
	stats.PaidInviteeCount = paid
	stats.CommissionCount = commissionCount
	stats.TotalCommissionMicrocredits = fromInt64(total)
	return stats, nil
}

// Invitees pages the users bound under referrerID, newest binding first, with
// each invitee's commission count and summed amount.
func (s *S) Invitees(ctx context.Context, referrerID string, limit, offset int) ([]api.ReferralInvitee, int64, error) {
	total, err := s.countOne(ctx, countBindingsByReferrerSQL, referrerID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, s.sql(selectInviteesSQL), referrerID, referrerID, limit, offset)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]api.ReferralInvitee, 0, limit)
	for rows.Next() {
		var (
			invitee   api.ReferralInvitee
			createdAt string
			amount    int64
		)
		if err := rows.Scan(&invitee.ReferredUserID, &createdAt, &invitee.CommissionCount, &amount); err != nil {
			return nil, 0, err
		}
		parsed, err := parseTime(createdAt)
		if err != nil {
			return nil, 0, err
		}
		invitee.CreatedAt = parsed
		invitee.CommissionMicrocredits = fromInt64(amount)
		out = append(out, invitee)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// OwnCommissions pages the commission rows where referrerID is the referrer,
// newest first.
func (s *S) OwnCommissions(ctx context.Context, referrerID string, query api.CommissionQuery) ([]api.CommissionRecord, int64, error) {
	page, pageSize := query.Page, query.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = api.DefaultPageSize
	}
	if pageSize > api.MaxPageSize {
		pageSize = api.MaxPageSize
	}
	total, err := s.countOne(ctx, countCommissionsByReferrerSQL, referrerID)
	if err != nil {
		return nil, 0, err
	}
	rows, err := s.db.Query(ctx, s.sql(selectCommissionsByReferrerSQL), referrerID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]api.CommissionRecord, 0, pageSize)
	for rows.Next() {
		var (
			record    api.CommissionRecord
			amount    int64
			createdAt string
		)
		if err := rows.Scan(&record.ID, &record.ReferrerUserID, &record.ReferredUserID, &record.OrderID,
			&amount, &record.ReferenceKey, &createdAt); err != nil {
			return nil, 0, err
		}
		record.AmountMicrocredits = fromInt64(amount)
		parsed, err := parseTime(createdAt)
		if err != nil {
			return nil, 0, err
		}
		record.CreatedAt = parsed
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// countOne returns the single-row COUNT(*) of one statement bound to referrerID.
func (s *S) countOne(ctx context.Context, statement, referrerID string) (int64, error) {
	rows, err := s.db.Query(ctx, s.sql(statement), referrerID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		return 0, err
	}
	return total, rows.Err()
}

// sumOne returns the single-row SUM of one amount statement bound to referrerID.
func (s *S) sumOne(ctx context.Context, statement, referrerID string) (int64, error) {
	rows, err := s.db.Query(ctx, s.sql(statement), referrerID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var total int64
	if err := rows.Scan(&total); err != nil {
		return 0, err
	}
	return total, rows.Err()
}

// Record stores one commission row. The unique reference_key makes the write
// idempotent: a replay returns recorded=false.
func (s *S) Record(ctx context.Context, record api.CommissionRecord) (bool, error) {
	amount, err := money(record.AmountMicrocredits)
	if err != nil {
		return false, err
	}
	affected, err := s.db.Exec(ctx, s.sql(insertCommissionSQL),
		record.ID, record.ReferrerUserID, record.ReferredUserID, record.OrderID,
		amount, record.ReferenceKey, timeText(record.CreatedAt))
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// Page lists commission rows newest first with the total count. Page is
// 1-based; a zero Page or PageSize is normalized to 1 / api.DefaultPageSize.
func (s *S) Page(ctx context.Context, query api.CommissionQuery) ([]api.CommissionRecord, int64, error) {
	page, pageSize := query.Page, query.PageSize
	if page < 1 {
		page = 1
	}
	if pageSize < 1 {
		pageSize = api.DefaultPageSize
	}
	if pageSize > api.MaxPageSize {
		pageSize = api.MaxPageSize
	}
	countRows, err := s.db.Query(ctx, s.sql(countCommissionsSQL))
	if err != nil {
		return nil, 0, err
	}
	var total int64
	if countRows.Next() {
		if scanErr := countRows.Scan(&total); scanErr != nil {
			countRows.Close()
			return nil, 0, scanErr
		}
	}
	if err := countRows.Err(); err != nil {
		countRows.Close()
		return nil, 0, err
	}
	countRows.Close()
	rows, err := s.db.Query(ctx, s.sql(selectCommissionsSQL), pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []api.CommissionRecord
	for rows.Next() {
		var (
			record    api.CommissionRecord
			amount    int64
			createdAt string
		)
		if err := rows.Scan(&record.ID, &record.ReferrerUserID, &record.ReferredUserID, &record.OrderID,
			&amount, &record.ReferenceKey, &createdAt); err != nil {
			return nil, 0, err
		}
		record.AmountMicrocredits = fromInt64(amount)
		parsed, err := parseTime(createdAt)
		if err != nil {
			return nil, 0, err
		}
		record.CreatedAt = parsed
		out = append(out, record)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, err
	}
	return out, total, nil
}

// money encodes a microcredit amount for a BIGINT column; an amount that does
// not fit is a caller error rather than a silent truncation.
func money(amount big.Int) (int64, error) {
	if !amount.IsInt64() {
		return 0, errors.New("affiliate/store: amount does not fit in BIGINT")
	}
	return amount.Int64(), nil
}

func fromInt64(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

// timeText encodes a timestamp as RFC3339Nano UTC text (the schema stores TEXT).
func timeText(at time.Time) string {
	if at.IsZero() {
		return ""
	}
	return at.UTC().Format(time.RFC3339Nano)
}

func parseTime(raw string) (time.Time, error) {
	if strings.TrimSpace(raw) == "" {
		return time.Time{}, nil
	}
	return time.Parse(time.RFC3339Nano, raw)
}

// sqlDB adapts *sql.DB to the neutral tx.DB port. Drivers are registered by
// cmd/, never here.
type sqlDB struct{ conn *sql.DB }

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB) tx.DB { return &sqlDB{conn: conn} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

// Atomic runs fn inside one transaction; the transaction is committed only when
// fn returns nil. The closure receives the store's neutral transaction view,
// never *sql.Tx.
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

// sqlTx is the transactional handle the store hands to its own closure.
type sqlTx struct{ tx *sql.Tx }

func (s *sqlTx) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := s.tx.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (tx.Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}

// Statements below are the store's whole SQL surface: portable `?` placeholders
// rebound by foundation/sqltext, text timestamps, and ON CONFLICT arbiters that
// repeat the partial unique index predicate (WHERE reference_key <> '').
const (
	selectProfileSQL = `SELECT user_id, commission_bps FROM affiliate_profiles WHERE code = ?`

	selectProfileByUserSQL = `SELECT code, commission_bps FROM affiliate_profiles WHERE user_id = ?`

	countBindingsByReferrerSQL = `SELECT COUNT(*) FROM affiliate_bindings WHERE referrer_user_id = ?`

	countPaidInviteesSQL = `SELECT COUNT(DISTINCT referred_user_id) FROM affiliate_commissions WHERE referrer_user_id = ?`

	countCommissionsByReferrerSQL = `SELECT COUNT(*) FROM affiliate_commissions WHERE referrer_user_id = ?`

	sumCommissionAmountSQL = `SELECT COALESCE(SUM(amount_microcredits), 0) FROM affiliate_commissions WHERE referrer_user_id = ?`

	selectInviteesSQL = `SELECT b.referred_user_id, b.created_at, COUNT(c.id), COALESCE(SUM(c.amount_microcredits), 0)
	FROM affiliate_bindings b
	LEFT JOIN affiliate_commissions c ON c.referred_user_id = b.referred_user_id AND c.referrer_user_id = ?
	WHERE b.referrer_user_id = ?
	GROUP BY b.id, b.referred_user_id, b.created_at
	ORDER BY b.created_at DESC, b.id DESC
	LIMIT ? OFFSET ?`

	selectCommissionsByReferrerSQL = `SELECT id, referrer_user_id, referred_user_id, order_id, amount_microcredits, reference_key, created_at
	FROM affiliate_commissions
	WHERE referrer_user_id = ?
	ORDER BY created_at DESC, id DESC
	LIMIT ? OFFSET ?`

	insertBindingSQL = `INSERT INTO affiliate_bindings (id, referrer_user_id, referred_user_id, created_at)
	VALUES (?, ?, ?, ?)
	ON CONFLICT (referred_user_id) DO NOTHING`

	selectBindingSQL = `SELECT b.referrer_user_id, COALESCE(p.commission_bps, 0)
	FROM affiliate_bindings b
	LEFT JOIN affiliate_profiles p ON p.user_id = b.referrer_user_id
	WHERE b.referred_user_id = ?`

	insertCommissionSQL = `INSERT INTO affiliate_commissions
	(id, referrer_user_id, referred_user_id, order_id, amount_microcredits, reference_key, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (reference_key) WHERE reference_key <> '' DO NOTHING`

	countCommissionsSQL = `SELECT COUNT(*) FROM affiliate_commissions`

	selectCommissionsSQL = `SELECT id, referrer_user_id, referred_user_id, order_id, amount_microcredits, reference_key, created_at
	FROM affiliate_commissions
	ORDER BY created_at DESC, id DESC
	LIMIT ? OFFSET ?`
)