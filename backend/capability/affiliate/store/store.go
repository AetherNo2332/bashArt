// Package store is the SQL persistence adapter of capability/affiliate. It
// owns affiliate_profiles, affiliate_bindings, affiliate_commissions and
// affiliate_bonus_grants and speaks the neutral foundation/tx DB port. It never
// touches credit_accounts or credit_ledger_entries: commission and bonus
// credits go through billing's public contract. Concurrency safety comes from
// the schema's unique indexes (affiliate_bindings.referred_user_id,
// affiliate_commissions.reference_key, affiliate_bonus_grants.reference_key)
// and the transaction of Bind; never from a process mutex.
package store

import (
	"context"
	"errors"
	"math/big"
	"time"

	"bashart/backend/capability/affiliate/api"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Deps is the store's complete dependency statement.
type Deps struct {
	DB tx.DB
	// Now is the injected wall clock; a nil clock is refused by New.
	Now func() time.Time
}

// S is the affiliate store.
type S struct {
	db  tx.DB
	now func() time.Time
}

var (
	// ErrMissingDB is returned when the store is built without a database port.
	ErrMissingDB = errors.New("affiliate/store: Deps.DB is required")
	// ErrMissingClock is returned when the store is built without a clock.
	ErrMissingClock = errors.New("affiliate/store: Deps.Now is required")
)

// New validates the ports. The dialect is frozen by sqldb.Open on the injected
// handle; the store no longer carries or validates a dialect itself.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	if deps.Now == nil {
		return nil, ErrMissingClock
	}
	return &S{db: deps.DB, now: deps.Now}, nil
}

// Lookup resolves a normalized affiliate code to its owner and per-promoter
// commission override; a missing code is the zero result and no error.
func (s *S) Lookup(ctx context.Context, code string) (string, int64, error) {
	rows, err := s.db.Query(ctx, selectProfileSQL, code)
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
		rows, err := tx.Query(ctx, selectProfileSQL, code)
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
		affected, err := tx.Exec(ctx, insertBindingSQL,
			promoter+"-"+referredUserID, promoter, referredUserID, sqldb.TimeText(at))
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
	rows, err := s.db.Query(ctx, selectBindingSQL, referredUserID)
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
	rows, err := s.db.Query(ctx, selectProfileByUserSQL, userID)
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

// EnsureProfile inserts an empty-override profile for userID carrying the
// generated code. inserted=false means the profile already existed; a code
// unique-index conflict surfaces as an error for the caller's retry loop.
func (s *S) EnsureProfile(ctx context.Context, userID, code string, at time.Time) (bool, error) {
	affected, err := s.db.Exec(ctx, insertProfileSQL, userID, code, sqldb.TimeText(at), sqldb.TimeText(at))
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// InviteeUserIDs returns the user IDs bound under referrerID, newest binding
// first. It backs the principal aggregate projection on the overview stats.
func (s *S) InviteeUserIDs(ctx context.Context, referrerID string) ([]string, error) {
	rows, err := s.db.Query(ctx, selectInviteeUserIDsSQL, referrerID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := make([]string, 0)
	for rows.Next() {
		var userID string
		if err := rows.Scan(&userID); err != nil {
			return nil, err
		}
		out = append(out, userID)
	}
	return out, rows.Err()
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
	rows, err := s.db.Query(ctx, selectInviteesSQL, referrerID, referrerID, limit, offset)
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
		parsed, err := sqldb.ParseTimeText(createdAt)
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
	rows, err := s.db.Query(ctx, selectCommissionsByReferrerSQL, referrerID, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	out := make([]api.CommissionRecord, 0, pageSize)
	for rows.Next() {
		var (
			record    api.CommissionRecord
			amount    int64
			credits   int64
			createdAt string
		)
		if err := rows.Scan(&record.ID, &record.ReferrerUserID, &record.ReferredUserID, &record.OrderID,
			&credits, &record.RateBPS, &amount, &record.ReferenceKey, &createdAt); err != nil {
			return nil, 0, err
		}
		record.OrderCreditsMicrocredits = fromInt64(credits)
		record.AmountMicrocredits = fromInt64(amount)
		parsed, err := sqldb.ParseTimeText(createdAt)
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
	rows, err := s.db.Query(ctx, statement, referrerID)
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
	rows, err := s.db.Query(ctx, statement, referrerID)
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
// idempotent: a replay returns recorded=false. Order credits and the applied
// rate are write-time snapshots.
func (s *S) Record(ctx context.Context, record api.CommissionRecord) (bool, error) {
	amount, err := money(record.AmountMicrocredits)
	if err != nil {
		return false, err
	}
	credits, err := money(record.OrderCreditsMicrocredits)
	if err != nil {
		return false, err
	}
	affected, err := s.db.Exec(ctx, insertCommissionSQL,
		record.ID, record.ReferrerUserID, record.ReferredUserID, record.OrderID,
		credits, record.RateBPS, amount, record.ReferenceKey, sqldb.TimeText(record.CreatedAt))
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// InsertGrant appends one affiliate bonus grant record. The unique
// reference_key makes the write idempotent: a replay returns inserted=false.
func (s *S) InsertGrant(ctx context.Context, record api.BonusGrantRecord) (bool, error) {
	amount, err := money(record.AmountMicrocredits)
	if err != nil {
		return false, err
	}
	affected, err := s.db.Exec(ctx, insertGrantSQL,
		record.ID, record.UserID, record.GrantType, record.GrantDay, record.ReferenceKey,
		amount, sqldb.TimeText(record.CreatedAt))
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// GrantRecordByType reads the most recent grant record of one user and grant
// type; an absent record is the zero result and no error.
func (s *S) GrantRecordByType(ctx context.Context, userID, grantType string) (api.BonusGrantRecord, error) {
	rows, err := s.db.Query(ctx, selectGrantByTypeSQL, userID, grantType)
	if err != nil {
		return api.BonusGrantRecord{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.BonusGrantRecord{}, rows.Err()
	}
	return scanGrant(rows)
}

// CheckinRecord reads the check-in record of one user on one day; an absent
// record is the zero result and no error.
func (s *S) CheckinRecord(ctx context.Context, userID, day string) (api.BonusGrantRecord, error) {
	rows, err := s.db.Query(ctx, selectCheckinGrantSQL, userID, day)
	if err != nil {
		return api.BonusGrantRecord{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.BonusGrantRecord{}, rows.Err()
	}
	return scanGrant(rows)
}

func scanGrant(rows Rows) (api.BonusGrantRecord, error) {
	var (
		record    api.BonusGrantRecord
		amount    int64
		createdAt string
	)
	if err := rows.Scan(&record.ID, &record.UserID, &record.GrantType, &record.GrantDay,
		&record.ReferenceKey, &amount, &createdAt); err != nil {
		return api.BonusGrantRecord{}, err
	}
	record.AmountMicrocredits = fromInt64(amount)
	parsed, err := sqldb.ParseTimeText(createdAt)
	if err != nil {
		return api.BonusGrantRecord{}, err
	}
	record.CreatedAt = parsed
	return record, rows.Err()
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
	countRows, err := s.db.Query(ctx, countCommissionsSQL)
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
	rows, err := s.db.Query(ctx, selectCommissionsSQL, pageSize, (page-1)*pageSize)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []api.CommissionRecord
	for rows.Next() {
		var (
			record    api.CommissionRecord
			amount    int64
			credits   int64
			createdAt string
		)
		if err := rows.Scan(&record.ID, &record.ReferrerUserID, &record.ReferredUserID, &record.OrderID,
			&credits, &record.RateBPS, &amount, &record.ReferenceKey, &createdAt); err != nil {
			return nil, 0, err
		}
		record.OrderCreditsMicrocredits = fromInt64(credits)
		record.AmountMicrocredits = fromInt64(amount)
		parsed, err := sqldb.ParseTimeText(createdAt)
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

// Statements below are the store's whole SQL surface: portable `?` placeholders,
// text timestamps, and ON CONFLICT arbiters that repeat the partial unique
// index predicate (WHERE reference_key <> '').
const (
	selectProfileSQL = `SELECT user_id, commission_bps FROM affiliate_profiles WHERE code = ?`

	selectProfileByUserSQL = `SELECT code, commission_bps FROM affiliate_profiles WHERE user_id = ?`

	insertProfileSQL = `INSERT INTO affiliate_profiles (user_id, code, commission_bps, created_at, updated_at)
	VALUES (?, ?, 0, ?, ?)
	ON CONFLICT (user_id) DO NOTHING`

	selectInviteeUserIDsSQL = `SELECT referred_user_id FROM affiliate_bindings
	WHERE referrer_user_id = ?
	ORDER BY created_at DESC, id DESC`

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

	selectCommissionsByReferrerSQL = `SELECT id, referrer_user_id, referred_user_id, order_id, order_credits_microcredits, rate_bps, amount_microcredits, reference_key, created_at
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
	(id, referrer_user_id, referred_user_id, order_id, order_credits_microcredits, rate_bps, amount_microcredits, reference_key, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (reference_key) WHERE reference_key <> '' DO NOTHING`

	countCommissionsSQL = `SELECT COUNT(*) FROM affiliate_commissions`

	selectCommissionsSQL = `SELECT id, referrer_user_id, referred_user_id, order_id, order_credits_microcredits, rate_bps, amount_microcredits, reference_key, created_at
	FROM affiliate_commissions
	ORDER BY created_at DESC, id DESC
	LIMIT ? OFFSET ?`

	insertGrantSQL = `INSERT INTO affiliate_bonus_grants
	(id, user_id, grant_type, grant_day, reference_key, amount_microcredits, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (reference_key) WHERE reference_key <> '' DO NOTHING`

	selectGrantByTypeSQL = `SELECT id, user_id, grant_type, grant_day, reference_key, amount_microcredits, created_at
	FROM affiliate_bonus_grants
	WHERE user_id = ? AND grant_type = ?
	ORDER BY created_at DESC, id DESC
	LIMIT 1`

	selectCheckinGrantSQL = `SELECT id, user_id, grant_type, grant_day, reference_key, amount_microcredits, created_at
	FROM affiliate_bonus_grants
	WHERE user_id = ? AND grant_type = 'checkin' AND grant_day = ?
	ORDER BY created_at DESC, id DESC
	LIMIT 1`
)
