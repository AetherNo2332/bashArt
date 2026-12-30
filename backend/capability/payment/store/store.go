// Package store is the SQL persistence adapter of capability/payment. It owns
// the five payment tables (topup_products, payment_orders,
// payment_notifications, payment_reconciliation_runs/items) and speaks the
// neutral foundation/tx DB port, so the SQL logic is testable without a live
// database. Concurrency safety comes from the schema's unique indexes
// (reference key, (user_id, idempotency_key), provider event id), from the
// Postgres row locks the two read-then-conditional-write paths take, and from
// row arithmetic inside one transaction — never from a process mutex.
//
// Dialect rules (placeholder rebinding, row locks, boolean/time codec) live in
// foundation/sqldb and are carried by the injected handle.
package store

import (
	"context"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/store/internal/money"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Deps is the store's complete dependency statement. DB is the neutral
// foundation/tx persistence port (injected as a foundation/sqldb handle).
type Deps struct {
	DB tx.DB
	// Now is the injected wall clock. Every timestamp the store mints itself
	// (a reconciliation run and its items) is read from it, so a test can pin
	// those rows and a replay is byte-identical. New refuses a nil clock
	// instead of falling back to the process clock.
	Now func() time.Time
	// Location is the business-day timezone used by PaidOn. Nil means UTC.
	Location *time.Location
}

// S is the payment store. It implements the Payments, ShopProduct and Patrol
// ports; the gateway is an external adapter injected by assembly/.
type S struct {
	db       tx.DB
	now      func() time.Time
	location *time.Location
}

var (
	// ErrMissingDB is returned when the store is built without a database port.
	ErrMissingDB = errors.New("payment/store: Deps.DB is required")
	// ErrMissingClock is returned when the store is built without a clock: the
	// store never falls back to time.Now, so a missing wall clock is a wiring
	// mistake caught by New, not a nondeterministic row later.
	ErrMissingClock = errors.New("payment/store: Deps.Now is required")
)

// New validates the ports. The dialect is frozen by the injected sqldb handle,
// not stored here. It fails closed: a missing database or a missing clock is an
// error, never a default.
func New(deps Deps) (*S, error) {
	if deps.DB == nil {
		return nil, ErrMissingDB
	}
	if deps.Now == nil {
		return nil, ErrMissingClock
	}
	location := deps.Location
	if location == nil {
		location = time.UTC
	}
	return &S{db: deps.DB, now: deps.Now, location: location}, nil
}

// sql returns the statement unchanged: placeholder rebinding belongs to the
// injected foundation/sqldb handle, so this store keeps no local dialect copy.
func (s *S) sql(statement string) string { return statement }

// stamp encodes one timestamp the store mints itself with the injected clock.
func (s *S) stamp() string { return sqldb.TimeText(s.now()) }

// count counts one scalar through the neutral port.
func (s *S) count(ctx context.Context, statement string, args []any) (int64, error) {
	rows, err := s.db.Query(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return 0, rows.Err()
	}
	var count int64
	if err := rows.Scan(&count); err != nil {
		return 0, err
	}
	return count, rows.Err()
}

// Product reads one top-up product. A missing row is the zero value: the caller
// decides on Product.ID == "" that the purchase cannot exist, so echoing the
// requested id back would make that guard unreachable.
func (s *S) Product(ctx context.Context, productID string) (api.Product, error) {
	rows, err := s.db.Query(ctx, s.sql(selectProductSQL), productID)
	if err != nil {
		return api.Product{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.Product{}, rows.Err()
	}
	var (
		product  api.Product
		credited int64
		active   bool
	)
	if err := rows.Scan(&product.ID, &product.Name, &credited, &product.PriceCents,
		&product.Currency, &product.Stock, &active,
		&product.Kind, &product.DurationMode, &product.StorageBytes, &product.StorageDays, &product.PerUserLimit); err != nil {
		return api.Product{}, err
	}
	product.Microcredits = credited
	product.Active = active
	return product, rows.Err()
}

// Create stores one checkout, reserving a stock unit in the same transaction.
func (s *S) Create(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, bool, error) {
	credited, err := money.Encode(order.CreditedMicrocredits)
	if err != nil {
		return api.PaymentOrder{}, false, err
	}
	var (
		stored  api.PaymentOrder
		created bool
	)
	err = s.db.Atomic(ctx, func(tx tx.Tx) error {
		// Take the product row lock before the order INSERT. On PostgreSQL
		// SELECT ... FOR UPDATE serializes two concurrent Create transactions for
		// the same product; each later statement then sees the other's committed
		// payment_orders row in its per-user-limit subquery. SQLite has a single
		// writer and s.lock renders no FOR UPDATE there.
		if err := s.lockProductRow(ctx, tx, order.ProductID); err != nil {
			return err
		}
		affected, err := tx.Exec(ctx, s.sql(insertPaymentOrderSQL),
			order.ID, order.UserID, order.ProductID, order.ProductName, order.Provider, order.AmountCents,
			order.Currency, order.Status, credited, sqldb.BoolArg(true, sqldb.DialectOf(s.db)),
			order.IdempotencyKey, sqldb.TimeText(order.CreatedAt), sqldb.TimeText(order.UpdatedAt),
			order.TradeNo, order.PaidCents, order.PayURL,
			sqldb.TimeText(order.PaidAt), sqldb.TimeText(order.CreditedAt),
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			stored, err = s.paymentByIdempotency(ctx, tx, order.UserID, order.IdempotencyKey)
			created = false
			return err
		}
		left, err := tx.Exec(ctx, s.sql(reserveStockSQL), sqldb.TimeText(order.UpdatedAt), order.ProductID,
			order.UserID, order.ProductID, order.ID)
		if err != nil {
			return err
		}
		if left == 0 {
			return api.ErrLimitExceeded
		}
		order.StockReserved = true
		stored, created = order, true
		return nil
	})
	if err != nil {
		return api.PaymentOrder{}, false, err
	}
	return stored, created, nil
}

// lockProductRow is the critical read of Create's per-user limit: on Postgres
// it locks the target topup_products row for the rest of the transaction, so
// a competing checkout waits until this transaction commits before its
// reserveStockSQL COUNT runs.
func (s *S) lockProductRow(ctx context.Context, tx tx.Tx, productID string) error {
	stmt := "SELECT id FROM topup_products WHERE id = ?"
	rows, err := tx.Query(ctx, stmt+sqldb.LockRow(stmt, sqldb.DialectOf(tx)), productID)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
	}
	return rows.Err()
}

// Find resolves a provider reference to its payment order.
func (s *S) Find(ctx context.Context, provider, providerOrderID string) (api.PaymentOrder, error) {
	rows, err := s.db.Query(ctx, s.sql(selectPaymentOrderSQL+" WHERE provider = ? AND provider_order_id = ?"), provider, providerOrderID)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	return scanPaymentOrder(rows)
}

// FindByID resolves one payment order by its identity. A missing row is the
// zero value, exactly like Find: the caller decides that an empty id means the
// order does not exist.
func (s *S) FindByID(ctx context.Context, orderID string) (api.PaymentOrder, error) {
	rows, err := s.db.Query(ctx, s.sql(selectPaymentOrderSQL+" WHERE id = ?"), orderID)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	return scanPaymentOrder(rows)
}

// paymentByIdempotency loads the checkout a replay points at.
func (s *S) paymentByIdempotency(ctx context.Context, db tx.Tx, userID, key string) (api.PaymentOrder, error) {
	rows, err := db.Query(ctx, s.sql(selectPaymentOrderSQL+" WHERE user_id = ? AND idempotency_key = ?"), userID, key)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	return scanPaymentOrder(rows)
}

// Advance writes one checkout and returns its stock unit when it is released.
func (s *S) Advance(ctx context.Context, order api.PaymentOrder, expectedStatus string) (api.PaymentOrder, error) {
	return s.AdvanceThen(ctx, order, expectedStatus, nil)
}

// AdvanceThen is Advance with a callback run last inside the same transaction.
// The row lock, the conditional status update and the stock release happen
// first; the callback then appends the governance entry of an administrator
// write on the same transaction handle. A callback error rolls the status
// change and the stock release back together; a conditional update that
// matched no row returns ErrIllegalTransition and runs no callback.
func (s *S) AdvanceThen(ctx context.Context, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error) {
	var stored api.PaymentOrder
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		advanced, err := s.advanceTx(ctx, tx, order, expectedStatus, then)
		if err != nil {
			return err
		}
		stored = advanced
		return nil
	})
	if err != nil {
		return api.PaymentOrder{}, err
	}
	return stored, nil
}

// advanceTx is the one conditional-write body: lock the row, apply the
// conditional update, release the stock unit when it stops being reserved and
// then run the caller's callback on the same transaction.
func (s *S) advanceTx(ctx context.Context, tx tx.Tx, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error) {
	credited, err := money.Encode(order.CreditedMicrocredits)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	// Lock the payment order row first: the stock decision below depends on
	// the row read here, so two concurrent closures of the same checkout
	// must not both see "reserved" and both return a unit. SQLite gets the
	// same read without FOR UPDATE.
	stmt := selectPaymentOrderSQL + " WHERE id = ?"
	rows, err := tx.Query(ctx, stmt+sqldb.LockRow(stmt, sqldb.DialectOf(tx)), order.ID)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	previous, err := scanPaymentOrder(rows)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	if previous.ID == "" {
		return api.PaymentOrder{}, api.ErrNotFound
	}
	// A paid/credited timestamp, once written, is never overwritten by a
	// later advance (replay or close path): the earlier timestamp wins.
	if !previous.PaidAt.IsZero() {
		order.PaidAt = previous.PaidAt
	}
	if !previous.CreditedAt.IsZero() {
		order.CreditedAt = previous.CreditedAt
	}
	affected, err := tx.Exec(ctx, s.sql(updatePaymentOrderSQL),
		order.Status, order.ProviderOrderID, credited, sqldb.BoolArg(order.StockReserved, sqldb.DialectOf(s.db)),
		sqldb.TimeText(order.UpdatedAt), order.TradeNo, order.PaidCents, order.PayURL,
		sqldb.TimeText(order.PaidAt), sqldb.TimeText(order.CreditedAt),
		order.ID, expectedStatus,
	)
	if err != nil {
		if sqldb.IsUniqueViolation(err) {
			return api.PaymentOrder{}, fmt.Errorf("%w: payment trade_no %q is already used by another order", api.ErrInvalidRequest, order.TradeNo)
		}
		return api.PaymentOrder{}, err
	}
	if affected == 0 {
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	if previous.StockReserved && !order.StockReserved {
		if _, err := tx.Exec(ctx, s.sql(releaseStockSQL), sqldb.TimeText(order.UpdatedAt), previous.ProductID); err != nil {
			return api.PaymentOrder{}, err
		}
	}
	if then != nil {
		if err := then(tx); err != nil {
			return api.PaymentOrder{}, err
		}
	}
	return order, nil
}

// AdvanceRefunded writes the refunded terminal state: status refunded plus the
// refunded_at/by/reason facts, conditional on the row still being
// expectedStatus. The then callback (the completion governance entry) runs last
// inside the same transaction; its error rolls the terminal write back. A
// conditional update that matched no row returns ErrIllegalTransition and runs
// no callback.
func (s *S) AdvanceRefunded(ctx context.Context, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error) {
	var stored api.PaymentOrder
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		advanced, err := s.advanceRefundedTx(ctx, tx, order, expectedStatus, then)
		if err != nil {
			return err
		}
		stored = advanced
		return nil
	})
	if err != nil {
		return api.PaymentOrder{}, err
	}
	return stored, nil
}

// advanceRefundedTx is the terminal-write body: lock the row, verify it is still
// expectedStatus, write the refunded facts, then run the completion callback.
func (s *S) advanceRefundedTx(ctx context.Context, tx tx.Tx, order api.PaymentOrder, expectedStatus string, then func(tx.Tx) error) (api.PaymentOrder, error) {
	stmt := selectPaymentOrderSQL + " WHERE id = ?"
	rows, err := tx.Query(ctx, stmt+sqldb.LockRow(stmt, sqldb.DialectOf(tx)), order.ID)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	previous, err := scanPaymentOrder(rows)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	if previous.ID == "" {
		return api.PaymentOrder{}, api.ErrNotFound
	}
	// A paid/credited timestamp and the already-stamped refund facts are never
	// overwritten by a terminal write: the earlier facts win on a replay.
	if !previous.PaidAt.IsZero() {
		order.PaidAt = previous.PaidAt
	}
	if !previous.CreditedAt.IsZero() {
		order.CreditedAt = previous.CreditedAt
	}
	if !previous.RefundedAt.IsZero() {
		order.RefundedAt = previous.RefundedAt
	}
	affected, err := tx.Exec(ctx, s.sql(updateRefundedOrderSQL),
		order.Status, sqldb.TimeText(order.RefundedAt), order.RefundedBy, order.RefundReason,
		sqldb.TimeText(order.UpdatedAt), order.ID, expectedStatus)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	if affected == 0 {
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	if then != nil {
		if err := then(tx); err != nil {
			return api.PaymentOrder{}, err
		}
	}
	return order, nil
}

// PaidOn returns the paid orders whose paid_at falls on the business-day date
// (parsed in the configured Location, UTC when none was supplied), oldest
// first. The reconciliation uses it for the local-to-provider direction.
//
// A row written before the paid_at column existed carries an empty paid_at and
// falls back to updated_at (the paid advance timestamp of that row). The stored
// timestamp is variable-width RFC3339Nano TEXT, so a range comparison on the
// full value would sort a fractional-second row before a whole-second row and
// drop the first second of the day. Fixed-width 9-digit UTC bounds for the
// half-open [local midnight, next local midnight) range keep both SQLite and
// PostgreSQL exact, including DST transitions.
func (s *S) PaidOn(ctx context.Context, day string) ([]api.PaymentOrder, error) {
	day = strings.TrimSpace(day)
	location := s.location
	if location == nil {
		location = time.UTC
	}
	parsed, err := time.ParseInLocation("2006-01-02", day, location)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, s.sql(selectPaymentOrderSQL+
		" WHERE status = ? AND COALESCE(NULLIF(paid_at, ''), updated_at) >= ? AND COALESCE(NULLIF(paid_at, ''), updated_at) < ? ORDER BY created_at ASC, id ASC"),
		"paid", parsed.UTC().Format(fixedUTCFormat), parsed.AddDate(0, 0, 1).UTC().Format(fixedUTCFormat))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.PaymentOrder
	for rows.Next() {
		order, err := scanPaymentOrderRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, order)
	}
	return out, rows.Err()
}

// Expired returns pending checkouts created at or before the cutoff, oldest
// first. The exact "at or before" comparison is evaluated on the parsed time in
// Go; the SQL applies the fixed-width UTC day prefix as a coarse index-friendly
// upper bound, and the ordered LIMIT happens afterwards.
func (s *S) Expired(ctx context.Context, before time.Time, limit int) ([]api.PaymentOrder, error) {
	if limit <= 0 {
		limit = 32
	}
	rows, err := s.db.Query(ctx, s.sql(selectPaymentOrderSQL+" WHERE status = ? AND substr(created_at, 1, 10) <= ? ORDER BY created_at ASC, id ASC"),
		"pending", before.UTC().Format("2006-01-02"))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var candidates []api.PaymentOrder
	for rows.Next() {
		order, err := scanPaymentOrderRow(rows)
		if err != nil {
			return nil, err
		}
		if order.CreatedAt.IsZero() || order.CreatedAt.After(before) {
			continue
		}
		candidates = append(candidates, order)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	sort.SliceStable(candidates, func(i, j int) bool {
		if candidates[i].CreatedAt.Equal(candidates[j].CreatedAt) {
			return candidates[i].ID < candidates[j].ID
		}
		return candidates[i].CreatedAt.Before(candidates[j].CreatedAt)
	})
	if len(candidates) > limit {
		candidates = candidates[:limit]
	}
	return candidates, nil
}

// ActivePayments counts the user's in-flight top-up orders.
func (s *S) ActivePayments(ctx context.Context, userID string) (int64, error) {
	return s.count(ctx, s.sql("SELECT COUNT(*) FROM payment_orders WHERE user_id = ? AND status = ?"), []any{userID, "pending"})
}

// reconciliationLease is how long a running claim holds the day's single slot
// before a later claimant may take it over. A crashed worker therefore cannot
// keep a day locked forever; a takeover starts a fresh attempt on the same row
// and fences the earlier claim's terminal writes.
const reconciliationLease = 5 * time.Minute

// ClaimReconciliation atomically takes the day's single run slot and returns the
// claim the terminal writes must match. A fresh day inserts a running attempt;
// a done/failed day starts a new attempt on the same row; a running row whose
// lease expired is taken over. A live running lease refuses with
// ErrReconciliationRunning instead of computing a second batch.
func (s *S) ClaimReconciliation(ctx context.Context, day, provider, runID string) (api.ReconciliationClaim, error) {
	var claim api.ReconciliationClaim
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		c, err := s.claimReconciliationTx(ctx, tx, day, provider, runID)
		if err != nil {
			return err
		}
		claim = c
		return nil
	})
	return claim, err
}

// FinishReconciliation closes a held claim as a successful run in one
// transaction: it re-verifies the claim still owns the running lease, writes the
// done header and counts, stores the item rows, then runs the optional callback
// (the administrator audit append) on the same transaction. A callback failure
// rolls the header, the items and the callback rows back together. A claim that
// no longer matches the row returns ErrReconciliationFenced and must not
// overwrite a newer attempt.
func (s *S) FinishReconciliation(ctx context.Context, claim api.ReconciliationClaim, report api.ReconcileReport, then func(tx.Tx) error) error {
	at := s.stamp()
	return s.db.Atomic(ctx, func(tx tx.Tx) error {
		if err := s.lockReconciliationDay(ctx, tx, claim.Day); err != nil {
			return err
		}
		res, err := tx.Exec(ctx, s.sql(finishReconciliationRunSQL),
			report.Checked, report.Mismatched, at, claim.Day, claim.RunID, claim.AttemptCount)
		if err != nil {
			return err
		}
		if res != 1 {
			return api.ErrReconciliationFenced
		}
		if _, err := tx.Exec(ctx, s.sql(deleteReconciliationItemsSQL), claim.Day); err != nil {
			return err
		}
		for i, item := range report.Items {
			parts := strings.SplitN(item, "|", 3)
			for len(parts) < 3 {
				parts = append(parts, "")
			}
			// The row id is the run id plus its position: two mismatches of the
			// same kind and the same (empty) order id must not collide.
			rowID := fmt.Sprintf("%s-%d", report.RunID, i)
			if _, err := tx.Exec(ctx, s.sql(insertReconciliationItemSQL),
				rowID, report.RunID, parts[1], parts[0], parts[2], at); err != nil {
				return err
			}
		}
		if then != nil {
			return then(tx)
		}
		return nil
	})
}

// FailReconciliation records a held claim as failed after the same claim
// verification as FinishReconciliation: status failed, finished_at, lease
// cleared, the closed-vocabulary failure code and a truncated safe summary;
// attempt_count is kept. A mismatched claim returns ErrReconciliationFenced.
func (s *S) FailReconciliation(ctx context.Context, claim api.ReconciliationClaim, failureCode, failureSummary string) error {
	at := s.stamp()
	return s.db.Atomic(ctx, func(tx tx.Tx) error {
		if err := s.lockReconciliationDay(ctx, tx, claim.Day); err != nil {
			return err
		}
		res, err := tx.Exec(ctx, s.sql(failReconciliationRunSQL),
			at, failureCode, failureSummary, claim.Day, claim.RunID, claim.AttemptCount)
		if err != nil {
			return err
		}
		if res != 1 {
			return api.ErrReconciliationFenced
		}
		return nil
	})
}

// claimReconciliationTx is the claim body inside one transaction: the day lock,
// the existing row read, then either the fresh insert or the takeover/rerun
// update plus the day's old detail rows.
func (s *S) claimReconciliationTx(ctx context.Context, tx tx.Tx, day, provider, runID string) (api.ReconciliationClaim, error) {
	if err := s.lockReconciliationDay(ctx, tx, day); err != nil {
		return api.ReconciliationClaim{}, err
	}
	existing, err := s.scanClaimRun(ctx, tx, day)
	if err != nil {
		return api.ReconciliationClaim{}, err
	}
	now := s.now().UTC()
	startedAt := sqldb.TimeText(now)
	leaseExpiresAt := sqldb.TimeText(now.Add(reconciliationLease))

	if existing.ID == "" {
		if _, err := tx.Exec(ctx, s.sql(insertReconciliationRunSQL),
			runID, day, provider, startedAt, leaseExpiresAt, sqldb.TimeText(now)); err != nil {
			return api.ReconciliationClaim{}, err
		}
		return api.ReconciliationClaim{RunID: runID, Day: day, Provider: provider, AttemptCount: 1}, nil
	}

	// A live lease still holds the day: refuse rather than overwrite the
	// in-flight run or compute a competing batch.
	if existing.Status == api.ReconciliationStatusRunning && !leaseExpired(existing.LeaseExpiresAt, now) {
		return api.ReconciliationClaim{}, api.ErrReconciliationRunning
	}

	attempt := existing.AttemptCount + 1
	if _, err := tx.Exec(ctx, s.sql(takeoverReconciliationRunSQL),
		runID, provider, startedAt, leaseExpiresAt, day); err != nil {
		return api.ReconciliationClaim{}, err
	}
	// A takeover or a rerun replaces the day's old detail: the stored report is
	// always the latest attempt (latest-attempt-per-day).
	if _, err := tx.Exec(ctx, s.sql(deleteReconciliationItemsSQL), day); err != nil {
		return api.ReconciliationClaim{}, err
	}
	return api.ReconciliationClaim{RunID: runID, Day: day, Provider: provider, AttemptCount: attempt}, nil
}

// claimRun is the existing-row projection the claim read needs.
type claimRun struct {
	ID             string
	Status         string
	AttemptCount   int64
	LeaseExpiresAt string
}

// scanClaimRun reads the existing run row for one day, returning the zero value
// when no row exists yet.
func (s *S) scanClaimRun(ctx context.Context, tx tx.Tx, day string) (claimRun, error) {
	rows, err := tx.Query(ctx, s.sql(selectReconciliationClaimRunSQL), day)
	if err != nil {
		return claimRun{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return claimRun{}, rows.Err()
	}
	var out claimRun
	var lease string
	if err := rows.Scan(&out.ID, &out.Status, &out.AttemptCount, &lease); err != nil {
		return claimRun{}, err
	}
	out.LeaseExpiresAt = lease
	return out, rows.Err()
}

// leaseExpired reports whether the lease held at now has lapsed. An empty or
// unparseable lease is treated as expired: a corrupt lease row must not be
// able to block the day forever.
func leaseExpired(leaseText string, now time.Time) bool {
	if strings.TrimSpace(leaseText) == "" {
		return true
	}
	lease, err := sqldb.ParseTimeText(leaseText)
	if err != nil {
		return true
	}
	return !now.Before(lease)
}

// lockReconciliationDay serializes concurrent same-day claim/finish/fail
// transactions on PostgreSQL with a transaction-scoped advisory lock. SQLite
// has a single writer per database, which already serializes these
// transactions.
//
// 特例（D4）：pg_advisory_xact_lock 是 Postgres 专有函数，SQLite 路径必须不
// 执行它。调用点在事务内（tx 为 Atomic 回调句柄），门控按句柄方言判定：
// 仅当 sqldb.DialectOf(tx) == sqldb.Postgres 时才发出该语句。
//
//arch:allow-dialect-branch: D4: Postgres-only pg_advisory_xact_lock; SQLite has a single writer per database and serializes these transactions itself.
func (s *S) lockReconciliationDay(ctx context.Context, tx tx.Tx, day string) error {
	if sqldb.DialectOf(tx) != sqldb.Postgres {
		return nil
	}
	rows, err := tx.Query(ctx, `SELECT pg_advisory_xact_lock(hashtext('bashart:payment:reconciliation:' || ?))`, day)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
	}
	return rows.Err()
}

// The statements below are the store's whole SQL surface. Placeholders are
// portable `?`; the injected sqldb handle rebinds them to `$n` for Postgres. A row lock is added
// by lock(), never written into a constant. Every idempotency index here is
// partial for empty keys, so the ON CONFLICT target repeats that predicate.
const (
	productColumns = `id, name, amount_microcredits, price_cents, currency, stock, active,
	kind, duration_mode, storage_bytes, storage_days, per_user_limit`

	selectProductSQL = `SELECT ` + productColumns + ` FROM topup_products WHERE id = ?`

	selectProductListSQL = `SELECT ` + productColumns + ` FROM topup_products`

	insertPaymentOrderSQL = `INSERT INTO payment_orders
	(id, user_id, product_id, product_name, provider, amount_cents, currency, status, credited_microcredits,
	 stock_reserved, idempotency_key, created_at, updated_at, trade_no, paid_cents, pay_url, paid_at, credited_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (user_id, idempotency_key) WHERE idempotency_key <> '' DO NOTHING`

	selectPaymentOrderSQL = `SELECT id, user_id, product_id, product_name, provider, provider_order_id, amount_cents,
	currency, status, credited_microcredits, stock_reserved, idempotency_key, created_at, updated_at,
	trade_no, paid_cents, pay_url, paid_at, credited_at,
	refunded_at, refunded_by, refund_reason
	FROM payment_orders`

	updatePaymentOrderSQL = `UPDATE payment_orders SET status = ?, provider_order_id = ?, credited_microcredits = ?,
	stock_reserved = ?, updated_at = ?, trade_no = ?, paid_cents = ?, pay_url = ?,
	paid_at = ?, credited_at = ? WHERE id = ? AND status = ?`

	// updateRefundedOrderSQL closes a refunding order into the refunded terminal
	// state: it writes only the refunded facts, conditional on the row still being
	// expectedStatus. The ordinary advance statement never touches these columns,
	// so a replay or a close cannot wipe a refunded row's terminal facts.
	updateRefundedOrderSQL = `UPDATE payment_orders SET status = ?,
	refunded_at = ?, refunded_by = ?, refund_reason = ?, updated_at = ?
	WHERE id = ? AND status = ?`

	reserveStockSQL = `UPDATE topup_products SET stock = stock - 1, updated_at = ?
	WHERE id = ? AND active = TRUE AND stock > 0
	  AND (per_user_limit <= 0 OR (
	    SELECT COUNT(*) FROM payment_orders
	    WHERE user_id = ? AND product_id = ? AND status NOT IN ('closed', 'failed') AND id <> ?
	  ) < per_user_limit)`

	releaseStockSQL = `UPDATE topup_products SET stock = stock + 1, updated_at = ? WHERE id = ?`

	deleteReconciliationItemsSQL = `DELETE FROM payment_reconciliation_items
	WHERE run_id IN (SELECT id FROM payment_reconciliation_runs WHERE day = ?)`

	selectReconciliationClaimRunSQL = `SELECT id, status, attempt_count, lease_expires_at
	FROM payment_reconciliation_runs WHERE day = ?`

	insertReconciliationRunSQL = `INSERT INTO payment_reconciliation_runs
	(id, day, provider, status, checked, mismatched, attempt_count, started_at, lease_expires_at, finished_at, failure_code, failure_summary, created_at)
	VALUES (?, ?, ?, 'running', 0, 0, 1, ?, ?, '', '', '', ?)`

	takeoverReconciliationRunSQL = `UPDATE payment_reconciliation_runs
	SET id = ?, provider = ?, status = 'running', checked = 0, mismatched = 0,
	    attempt_count = attempt_count + 1, started_at = ?, lease_expires_at = ?,
	    finished_at = '', failure_code = '', failure_summary = ''
	WHERE day = ?`

	finishReconciliationRunSQL = `UPDATE payment_reconciliation_runs
	SET status = 'done', checked = ?, mismatched = ?, finished_at = ?,
	    lease_expires_at = '', failure_code = '', failure_summary = ''
	WHERE day = ? AND id = ? AND attempt_count = ? AND status = 'running'`

	failReconciliationRunSQL = `UPDATE payment_reconciliation_runs
	SET status = 'failed', finished_at = ?, lease_expires_at = '',
	    failure_code = ?, failure_summary = ?
	WHERE day = ? AND id = ? AND attempt_count = ? AND status = 'running'`

	insertReconciliationItemSQL = `INSERT INTO payment_reconciliation_items (id, run_id, payment_order_id, kind, detail, created_at)
	VALUES (?, ?, ?, ?, ?, ?)`
)

// scanPaymentOrder decodes the first matching order on an open rows handle.
func scanPaymentOrder(rows Rows) (api.PaymentOrder, error) {
	defer rows.Close()
	if !rows.Next() {
		return api.PaymentOrder{}, rows.Err()
	}
	order, err := scanPaymentOrderRow(rows)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	return order, rows.Err()
}

// scanPaymentOrderRow decodes the payment order column list on an open rows
// handle, so list queries (PaidOn, Expired) can reuse the same scan.
func scanPaymentOrderRow(rows Rows) (api.PaymentOrder, error) {
	var (
		order          api.PaymentOrder
		credited       int64
		stockReserved  bool
		created, up    string
		paidAt         string
		creditedAt     string
		refundedAt     string
	)
	if err := rows.Scan(&order.ID, &order.UserID, &order.ProductID, &order.ProductName, &order.Provider,
		&order.ProviderOrderID, &order.AmountCents, &order.Currency, &order.Status,
		&credited, &stockReserved, &order.IdempotencyKey, &created, &up,
		&order.TradeNo, &order.PaidCents, &order.PayURL, &paidAt, &creditedAt,
		&refundedAt, &order.RefundedBy, &order.RefundReason); err != nil {
		return api.PaymentOrder{}, err
	}
	order.CreditedMicrocredits = credited
	order.StockReserved = stockReserved
	var err error
	if order.CreatedAt, err = sqldb.ParseTimeText(created); err != nil {
		return api.PaymentOrder{}, err
	}
	if order.UpdatedAt, err = sqldb.ParseTimeText(up); err != nil {
		return api.PaymentOrder{}, err
	}
	if order.PaidAt, err = sqldb.ParseTimeText(paidAt); err != nil {
		return api.PaymentOrder{}, err
	}
	if order.CreditedAt, err = sqldb.ParseTimeText(creditedAt); err != nil {
		return api.PaymentOrder{}, err
	}
	if order.RefundedAt, err = sqldb.ParseTimeText(refundedAt); err != nil {
		return api.PaymentOrder{}, err
	}
	return order, nil
}
