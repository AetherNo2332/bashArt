// Package store is the persistence adapter of the storagequota capability: it
// owns the three owned tables (user_storage_grants, user_storage_states,
// upload_reservations) and the read-only net-caliber subtraction against
// resources / storage_locations. All statements use portable ? placeholders;
// the dialect is frozen once on the injected handle. No database/sql import
// reaches invariant code.
package store

import (
	"context"
	"crypto/rand"
	"errors"
	"fmt"
	"time"

	"bashart/backend/capability/storagequota/api"
	"bashart/backend/foundation/id"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Deps freezes the store's external inputs. DB is the frozen dialect handle;
// Now and NewID are injected; ResolveBase resolves the per-user policy base
// for the over-limit mark/clear comparisons.
type Deps struct {
	DB         tx.DB
	Now        func() time.Time
	NewID      func() (string, error)
	ResolveBase func(ctx context.Context, userID string) (int64, error)
}

// S is the immutable store adapter. It holds no mutable state: the database
// handle and the injected function values are fixed at construction.
type S struct {
	db          tx.DB
	now         func() time.Time
	newID       func() (string, error)
	resolveBase func(ctx context.Context, userID string) (int64, error)
}

// New validates and freezes the store.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, fmt.Errorf("storagequota/store: DB handle is required")
	}
	if deps.Now == nil {
		return nil, fmt.Errorf("storagequota/store: Now clock is required")
	}
	newID := deps.NewID
	if newID == nil {
		gen, err := id.New(id.Deps{Now: deps.Now, Rand: rand.Reader})
		if err != nil {
			return nil, fmt.Errorf("storagequota/store: id generator: %w", err)
		}
		newID = gen.UUIDv4
	}
	return &S{db: deps.DB, now: deps.Now, newID: newID, resolveBase: deps.ResolveBase}, nil
}

func (s *S) base(ctx context.Context, userID string) int64 {
	if s.resolveBase == nil {
		return api.DefaultBaseBytes
	}
	base, err := s.resolveBase(ctx, userID)
	if err != nil || base < 0 {
		return api.DefaultBaseBytes
	}
	return base
}

func (s *S) exec(ctx context.Context, statement string, args ...any) (int64, error) {
	return s.db.Exec(ctx, statement, args...)
}

func (s *S) query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.db.Query(ctx, statement, args...)
}

// oneRow reads the first row of a single-row query; an empty result maps to
// api.ErrNotFound.
func (s *S) oneRow(ctx context.Context, statement string, scan func(Rows) error, args ...any) error {
	rows, err := s.query(ctx, statement, args...)
	if err != nil {
		return fmt.Errorf("%w: query: %w", api.ErrStoreUnavailable, err)
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return fmt.Errorf("%w: iterate: %w", api.ErrStoreUnavailable, err)
		}
		return api.ErrNotFound
	}
	if err := scan(rows); err != nil {
		return fmt.Errorf("%w: scan: %w", api.ErrStoreUnavailable, err)
	}
	return nil
}

// ---------- reservations ----------

const insertReservationSQL = `INSERT INTO upload_reservations
	(id, user_id, size, day, upload_key, expires_at, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?)`

const selectReservationSQL = `SELECT id, user_id, size, day, upload_key, expires_at, created_at
	FROM upload_reservations WHERE user_id = ? AND upload_key = ?`

const deleteReservationSQL = `DELETE FROM upload_reservations WHERE user_id = ? AND upload_key = ?`

const selectUsageSQL = `SELECT
	COALESCE(SUM(CASE WHEN expires_at > ? THEN size ELSE 0 END), 0),
	COALESCE(SUM(CASE WHEN expires_at > ? AND day = ? THEN size ELSE 0 END), 0)
	FROM upload_reservations WHERE user_id = ?`

// InsertReservation records one admission promise. A live reservation already
// held for the same (user_id, upload_key) is an ErrInvalidInput: the facade
// reads the winner back in that race.
func (s *S) InsertReservation(ctx context.Context, r api.Reservation) error {
	_, err := s.exec(ctx, insertReservationSQL,
		r.ID, r.UserID, r.Size, r.Day, r.UploadKey,
		sqldb.TimeText(r.ExpiresAt), sqldb.TimeText(r.CreatedAt),
	)
	if err != nil {
		if sqldb.IsUniqueViolation(err) {
			return api.ErrInvalidInput
		}
		return fmt.Errorf("%w: insert reservation: %w", api.ErrStoreUnavailable, err)
	}
	return nil
}

// Reservation reads one live-or-expired promise by upload identity.
func (s *S) Reservation(ctx context.Context, userID, uploadKey string) (api.Reservation, error) {
	var r api.Reservation
	var expiresAt, createdAt sqldb.NullString
	err := s.oneRow(ctx, selectReservationSQL, func(rows Rows) error {
		return rows.Scan(&r.ID, &r.UserID, &r.Size, &r.Day, &r.UploadKey, &expiresAt, &createdAt)
	}, userID, uploadKey)
	if err != nil {
		return api.Reservation{}, err
	}
	r.ExpiresAt = decodeTime(expiresAt.String)
	r.CreatedAt = decodeTime(createdAt.String)
	return r, nil
}

// ReleaseReservation deletes the promise of one upload identity and returns
// the deleted row. ErrNotFound marks an absent reservation.
func (s *S) ReleaseReservation(ctx context.Context, userID, uploadKey string) (api.Reservation, error) {
	r, err := s.Reservation(ctx, userID, uploadKey)
	if err != nil {
		return api.Reservation{}, err
	}
	affected, err := s.exec(ctx, deleteReservationSQL, userID, uploadKey)
	if err != nil {
		return api.Reservation{}, fmt.Errorf("%w: delete reservation: %w", api.ErrStoreUnavailable, err)
	}
	if affected == 0 {
		return api.Reservation{}, api.ErrNotFound
	}
	return r, nil
}

// Usage sums live reservations: total reserved bytes and the current UTC day's
// total for the upload budget.
func (s *S) Usage(ctx context.Context, userID, day string, now time.Time) (reserved, daily int64, err error) {
	var reservedN, dailyN sqldb.NullFloat64
	err = s.oneRow(ctx, selectUsageSQL, func(rows Rows) error {
		return rows.Scan(&reservedN, &dailyN)
	}, sqldb.TimeText(now), sqldb.TimeText(now), day, userID)
	if err != nil {
		return 0, 0, err
	}
	return int64(reservedN.Float64), int64(dailyN.Float64), nil
}

// ---------- state ----------

// selectStateSQL reads the gross committed used_bytes, the active grant ledger
// bytes and the over-limit start clock. The net quota caliber (ready resources
// bound to a user-scope OSS location are excluded) is applied above the store
// through the api.UsageExclusion port; resources / storage_locations are owned
// by assets and are never read here (R6).
const selectStateSQL = `SELECT
	COALESCE((SELECT used_bytes FROM user_storage_states WHERE user_id = ?), 0),
	COALESCE((SELECT SUM(bytes) FROM user_storage_grants
	  WHERE user_id = ? AND revoked_at IS NULL AND starts_at <= ?
	    AND (expires_at IS NULL OR expires_at > ?)), 0),
	COALESCE((SELECT over_limit_since FROM user_storage_states WHERE user_id = ?), '')`

// State reads the gross committed used bytes, the active grant ledger bytes and
// the over-limit start clock. The caller applies the user-scope exclusion to
// arrive at the net used bytes.
func (s *S) State(ctx context.Context, userID string) (used, granted int64, overSince time.Time, err error) {
	now := s.now()
	var grantedN, usedN sqldb.NullFloat64
	var overSinceRaw sqldb.NullString
	err = s.oneRow(ctx, selectStateSQL, func(rows Rows) error {
		return rows.Scan(&usedN, &grantedN, &overSinceRaw)
	}, userID, userID, sqldb.TimeText(now), sqldb.TimeText(now), userID)
	if err != nil {
		return 0, 0, time.Time{}, err
	}
	used = int64(usedN.Float64)
	if used < 0 {
		used = 0
	}
	granted = int64(grantedN.Float64)
	overSince = decodeTime(overSinceRaw.String)
	return used, granted, overSince, nil
}

// ---------- grants ----------

const insertGrantSQL = `INSERT INTO user_storage_grants
	(id, user_id, source, payment_order_id, product_id, product_name, bytes, duration_days,
	 starts_at, expires_at, revoked_at, revoked_by, revoke_reason, reference_key, note, created_by, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

const listGrantsSQL = `SELECT id, user_id, source, payment_order_id, product_id, product_name, bytes,
	duration_days, starts_at, expires_at, revoked_at, revoked_by, revoke_reason, reference_key, note,
	created_by, created_at
	FROM user_storage_grants WHERE user_id = ? ORDER BY created_at DESC, id DESC`

const selectGrantOwnerSQL = `SELECT user_id, revoked_at FROM user_storage_grants WHERE id = ?`

const selectGrantReferenceSQL = `SELECT id, user_id, source, revoked_at FROM user_storage_grants WHERE reference_key = ?`

const revokeGrantSQL = `UPDATE user_storage_grants
	SET revoked_at = ?, revoked_by = ?, revoke_reason = ?
	WHERE id = ? AND user_id = ? AND revoked_at IS NULL`

const revokeGrantByReferenceSQL = `UPDATE user_storage_grants
	SET revoked_at = ?, revoked_by = ?, revoke_reason = ?
	WHERE reference_key = ? AND revoked_at IS NULL`

// ListGrants returns one account's full ledger, newest first.
func (s *S) ListGrants(ctx context.Context, userID string) ([]api.StorageGrant, error) {
	rows, err := s.query(ctx, listGrantsSQL, userID)
	if err != nil {
		return nil, fmt.Errorf("%w: list grants: %w", api.ErrStoreUnavailable, err)
	}
	defer rows.Close()

	out := []api.StorageGrant{}
	for rows.Next() {
		var g api.StorageGrant
		var paymentOrderID, productID, productName, referenceKey, note, createdBy sqldb.NullString
		var startsAt, expiresAt, revokedAt, revokedBy, revokeReason, createdAt sqldb.NullString
		if err := rows.Scan(&g.ID, &g.UserID, &g.Source, &paymentOrderID, &productID, &productName,
			&g.Bytes, &g.DurationDays, &startsAt, &expiresAt, &revokedAt, &revokedBy, &revokeReason,
			&referenceKey, &note, &createdBy, &createdAt); err != nil {
			return nil, fmt.Errorf("%w: scan grant: %w", api.ErrStoreUnavailable, err)
		}
		g.PaymentOrderID = paymentOrderID.String
		g.ProductID = productID.String
		g.ProductName = productName.String
		g.ReferenceKey = referenceKey.String
		g.Note = note.String
		g.CreatedBy = createdBy.String
		g.StartsAt = decodeTime(startsAt.String)
		g.ExpiresAt = decodeTime(expiresAt.String)
		g.RevokedAt = decodeTime(revokedAt.String)
		g.RevokedBy = revokedBy.String
		g.RevokeReason = revokeReason.String
		g.CreatedAt = decodeTime(createdAt.String)
		out = append(out, g)
	}
	if err := rows.Err(); err != nil {
		return nil, fmt.Errorf("%w: iterate grants: %w", api.ErrStoreUnavailable, err)
	}
	return out, nil
}

// InsertGrant appends one ledger row. A non-empty reference_key already held
// by another row returns ErrGrantReferenceKeyTaken; the duplicate issuance is
// not written. A new active grant clears the over-limit clock once the account
// is back within its effective grant.
func (s *S) InsertGrant(ctx context.Context, g api.StorageGrant) error {
	_, err := s.exec(ctx, insertGrantSQL,
		g.ID, g.UserID, g.Source, g.PaymentOrderID, g.ProductID, g.ProductName,
		g.Bytes, g.DurationDays, sqldb.TimeText(g.StartsAt), sqldb.NullableTime(g.ExpiresAt),
		nil, "", "", g.ReferenceKey, g.Note, g.CreatedBy, sqldb.TimeText(g.CreatedAt),
	)
	if err != nil {
		if sqldb.IsUniqueViolation(err) {
			return api.ErrGrantReferenceKeyTaken
		}
		return fmt.Errorf("%w: insert grant: %w", api.ErrStoreUnavailable, err)
	}
	if _, err := s.exec(ctx, clearOverLimitSQL,
		sqldb.TimeText(g.CreatedAt), g.UserID, s.base(ctx, g.UserID), g.UserID,
		sqldb.TimeText(g.StartsAt), sqldb.TimeText(g.StartsAt),
	); err != nil {
		return fmt.Errorf("%w: clear over-limit clock: %w", api.ErrStoreUnavailable, err)
	}
	return nil
}

// RevokeGrant marks one active row revoked. A missing/foreign row is
// ErrNotFound; an already-revoked row is an idempotent no-op.
func (s *S) RevokeGrant(ctx context.Context, userID, grantID, revokedBy, reason string, now time.Time) error {
	var owner sqldb.NullString
	var revokedAtRaw sqldb.NullString
	err := s.oneRow(ctx, selectGrantOwnerSQL, func(rows Rows) error {
		return rows.Scan(&owner, &revokedAtRaw)
	}, grantID)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.ErrNotFound
		}
		return err
	}
	if owner.String != userID {
		return api.ErrNotFound
	}
	if revokedAtRaw.String != "" {
		return nil // already revoked: idempotent no-op
	}
	affected, err := s.exec(ctx, revokeGrantSQL,
		sqldb.TimeText(now), revokedBy, reason, grantID, userID,
	)
	if err != nil {
		return fmt.Errorf("%w: revoke grant: %w", api.ErrStoreUnavailable, err)
	}
	if affected == 0 {
		return nil
	}
	return nil
}

// RevokeGrantByReference reclaims the row carrying one reference_key. The key
// is unique on the ledger, so the lookup matches at most one row. A missing key
// is ErrNotFound; a non-payment source row is ErrInvalidInput (admin grants
// revoke through the by-id path); an already-revoked row is an idempotent
// no-op. The row is never deleted. An already-expired row is still marked
// revoked so the reclaim is recorded; the active-bytes query already excludes
// it by time.
func (s *S) RevokeGrantByReference(ctx context.Context, referenceKey, revokedBy, reason string, now time.Time) error {
	var grantID, owner, source, revokedAtRaw sqldb.NullString
	err := s.oneRow(ctx, selectGrantReferenceSQL, func(rows Rows) error {
		return rows.Scan(&grantID, &owner, &source, &revokedAtRaw)
	}, referenceKey)
	if err != nil {
		if errors.Is(err, api.ErrNotFound) {
			return api.ErrNotFound
		}
		return err
	}
	if source.String != api.GrantSourcePayment {
		return api.ErrInvalidInput
	}
	if revokedAtRaw.String != "" {
		return nil // already revoked: idempotent no-op
	}
	affected, err := s.exec(ctx, revokeGrantByReferenceSQL,
		sqldb.TimeText(now), revokedBy, reason, referenceKey,
	)
	if err != nil {
		return fmt.Errorf("%w: revoke grant by reference: %w", api.ErrStoreUnavailable, err)
	}
	if affected == 0 {
		return nil
	}
	return nil
}

// ---------- usage counter ----------

const upsertUsageSQL = `INSERT INTO user_storage_states (user_id, used_bytes, updated_at)
	VALUES (?, ?, ?)
	ON CONFLICT (user_id) DO UPDATE SET used_bytes = user_storage_states.used_bytes + ?, updated_at = ?`

const markOverLimitSQL = `UPDATE user_storage_states SET over_limit_since = ?
	WHERE user_id = ? AND over_limit_since IS NULL
	  AND used_bytes > ? + COALESCE(
	    (SELECT SUM(bytes) FROM user_storage_grants
	     WHERE user_id = ? AND revoked_at IS NULL AND starts_at <= ?
	       AND (expires_at IS NULL OR expires_at > ?)), 0)`

const clearOverLimitSQL = `UPDATE user_storage_states SET over_limit_since = NULL, updated_at = ?
	WHERE user_id = ? AND over_limit_since IS NOT NULL
	  AND used_bytes <= ? + COALESCE(
	    (SELECT SUM(bytes) FROM user_storage_grants
	     WHERE user_id = ? AND revoked_at IS NULL AND starts_at <= ?
	       AND (expires_at IS NULL OR expires_at > ?)), 0)`

const reclaimUsageSQL = `UPDATE user_storage_states
	SET used_bytes = CASE WHEN used_bytes >= ? THEN used_bytes - ? ELSE 0 END, updated_at = ?
	WHERE user_id = ?`

const selectOverSinceSQL = `SELECT COALESCE(over_limit_since, '') FROM user_storage_states WHERE user_id = ?`

// CommitUsage adds sizeBytes to the committed counter and starts the grace
// clock on the first breach; it returns the recorded over-limit start.
func (s *S) CommitUsage(ctx context.Context, userID string, size int64, now time.Time) (time.Time, error) {
	if _, err := s.exec(ctx, upsertUsageSQL,
		userID, size, sqldb.TimeText(now), size, sqldb.TimeText(now),
	); err != nil {
		return time.Time{}, fmt.Errorf("%w: commit usage: %w", api.ErrStoreUnavailable, err)
	}
	if _, err := s.exec(ctx, markOverLimitSQL,
		sqldb.TimeText(now), userID, s.base(ctx, userID), userID,
		sqldb.TimeText(now), sqldb.TimeText(now),
	); err != nil {
		return time.Time{}, fmt.Errorf("%w: mark over limit: %w", api.ErrStoreUnavailable, err)
	}
	var raw sqldb.NullString
	if err := s.oneRow(ctx, selectOverSinceSQL, func(rows Rows) error {
		return rows.Scan(&raw)
	}, userID); err != nil {
		return time.Time{}, err
	}
	return decodeTime(raw.String), nil
}

// ReclaimUsage subtracts sizeBytes (clamped at zero) and clears the grace clock
// once back within the effective grant.
func (s *S) ReclaimUsage(ctx context.Context, userID string, size int64, now time.Time) error {
	if _, err := s.exec(ctx, reclaimUsageSQL,
		size, size, sqldb.TimeText(now), userID,
	); err != nil {
		return fmt.Errorf("%w: reclaim usage: %w", api.ErrStoreUnavailable, err)
	}
	if _, err := s.exec(ctx, clearOverLimitSQL,
		sqldb.TimeText(now), userID, s.base(ctx, userID), userID,
		sqldb.TimeText(now), sqldb.TimeText(now),
	); err != nil {
		return fmt.Errorf("%w: clear over limit: %w", api.ErrStoreUnavailable, err)
	}
	return nil
}

func decodeTime(raw string) time.Time {
	parsed, err := sqldb.ParseTimeText(raw)
	if err != nil {
		return time.Time{}
	}
	return parsed
}
