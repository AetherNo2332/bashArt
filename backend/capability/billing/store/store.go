// Package store is the SQL persistence adapter of capability/billing. It owns
// every write path of the capability and speaks a narrow DB port, so the SQL
// logic is testable without a live database. Concurrency safety comes from the
// schema's unique indexes (reference_key, (user_id, idempotency_key),
// redeem_codes.code, referral_bindings.referred_user_id), from the Postgres row
// locks the two read-then-conditional-write paths take, and from row arithmetic
// inside one transaction — never from a process mutex.
//
// Every dialect rule lives in store/internal/query and is asserted for both
// dialects, and store/sqlite_test.go runs the whole port against a real migrated
// SQLite database so a statement that only works on one engine fails the build.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"math/big"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/store/internal/query"
)

// Dialect selects SQL placeholder and boolean rules.
type Dialect string

const (
	Postgres Dialect = "postgres"
	SQLite   Dialect = "sqlite"
)

// Rows is the narrow read port (satisfied by *sql.Rows).
type Rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close() error
}

// DB is the narrow persistence port. Atomic runs fn inside one transaction and
// is the only place a transaction is opened: business subpackages never see it.
type DB interface {
	Exec(ctx context.Context, statement string, args ...any) (int64, error)
	Query(ctx context.Context, statement string, args ...any) (Rows, error)
	Atomic(ctx context.Context, fn func(DB) error) error
}

// Deps is the store's complete dependency statement.
type Deps struct {
	DB      DB
	Dialect Dialect
	// Now is the injected wall clock. Every timestamp the store mints itself
	// (a reconciliation run and its items, a commission row) is read from it, so
	// a test can pin those rows and a replay is byte-identical. New refuses a
	// nil clock instead of falling back to the process clock.
	Now func() time.Time
}

// S is the billing store. It implements the ledger, order, patrol, shop, payment
// and referral ports; the backoff KV and the payment gateway are external
// adapters injected by assembly/.
type S struct {
	db      DB
	dialect Dialect
	now     func() time.Time
}

var (
	// ErrMissingDB is returned when the store is built without a database port.
	ErrMissingDB = errors.New("billing/store: Deps.DB is required")
	// ErrMissingClock is returned when the store is built without a clock: the
	// store never falls back to time.Now, so a missing wall clock is a wiring
	// mistake caught by New, not a nondeterministic row later.
	ErrMissingClock = errors.New("billing/store: Deps.Now is required")
	// ErrUnknownDialect is returned for a dialect the store cannot speak.
	ErrUnknownDialect = errors.New("billing/store: Deps.Dialect must be postgres or sqlite")
)

// New validates the ports and freezes the dialect. It fails closed: a missing
// database or a missing clock is an error, never a default.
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

// sql rebinds one statement for the configured dialect.
func (s *S) sql(statement string) string { return query.Rebind(statement, string(s.dialect)) }

// lock renders the statement of a critical read: rebound placeholders plus, on
// Postgres, the row-lock clause. The store's "read then conditionally update"
// sequences use it so two writers cannot both pass the read (the financial bug
// the old finance_billing.go account row lock and payment.go order row lock
// prevented). SQLite never receives FOR UPDATE: it has no row locks and its
// write transaction already serializes.
func (s *S) lock(statement string) string {
	return query.LockRow(statement, string(s.dialect))
}

// stamp encodes one timestamp the store mints itself with the injected clock.
func (s *S) stamp() string { return query.Time(s.now()) }

// Apply appends one ledger entry and moves the account in one transaction.
func (s *S) Apply(ctx context.Context, entry api.LedgerEntry, availableDelta, reservedDelta big.Int) (api.Account, bool, error) {
	amount, err := query.Money(entry.AmountMicrocredits)
	if err != nil {
		return api.Account{}, false, err
	}
	available, err := query.Money(availableDelta)
	if err != nil {
		return api.Account{}, false, err
	}
	reserved, err := query.Money(reservedDelta)
	if err != nil {
		return api.Account{}, false, err
	}
	var (
		account api.Account
		applied bool
	)
	err = s.db.Atomic(ctx, func(tx DB) error {
		if _, err := tx.Exec(ctx, s.sql(ensureAccountSQL), entry.UserID); err != nil {
			return err
		}
		// Take the account row lock before reading anything else: on Postgres
		// this is the serialization point of every movement of one account, so
		// the reference-key probe below cannot go stale between the check and
		// the conditional update. The locked snapshot is the one the movement is
		// computed from, which is why the snapshots written to the entry are
		// exact without a second round trip. SQLite runs the same read without
		// FOR UPDATE and is serialized by its write transaction instead.
		current, err := s.lockedAccount(ctx, tx, entry.UserID)
		if err != nil {
			return err
		}
		seen, err := tx.Query(ctx, s.sql(selectReferenceSQL), entry.ReferenceKey)
		if err != nil {
			return err
		}
		duplicate := seen.Next()
		if err := seen.Err(); err != nil {
			seen.Close()
			return err
		}
		seen.Close()
		if duplicate {
			account = current
			applied = false
			return nil
		}
		affected, err := tx.Exec(ctx, s.sql(updateAccountSQL), available, reserved, entry.UserID, available, reserved)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrInsufficientCredits
		}
		// The row lock above makes this arithmetic exact: no other writer can
		// move the row between the locked read and this update.
		account = api.Account{
			UserID:                entry.UserID,
			AvailableMicrocredits: query.FromInt64(current.AvailableMicrocredits.Int64() + available),
			ReservedMicrocredits:  query.FromInt64(current.ReservedMicrocredits.Int64() + reserved),
			Version:               current.Version + 1,
		}
		if _, err := tx.Exec(ctx, s.sql(insertEntrySQL),
			entry.ID, entry.UserID, entry.EntryType, amount, account.AvailableMicrocredits.Int64(),
			account.ReservedMicrocredits.Int64(),
			entry.ReferenceKey, entry.OrderID, entry.ActorUserID, entry.Memo, query.Time(entry.CreatedAt),
		); err != nil {
			return err
		}
		applied = true
		return nil
	})
	if err != nil {
		return api.Account{}, false, err
	}
	return account, applied, nil
}

// Account returns the current balance snapshot.
func (s *S) Account(ctx context.Context, userID string) (api.Account, error) {
	return s.account(ctx, s.db, userID)
}

// account reads one account row inside the given handle.
func (s *S) account(ctx context.Context, db DB, userID string) (api.Account, error) {
	return s.readAccount(ctx, db, s.sql(selectAccountSQL), userID)
}

// lockedAccount reads and locks one account row: the critical read of Apply.
func (s *S) lockedAccount(ctx context.Context, db DB, userID string) (api.Account, error) {
	return s.readAccount(ctx, db, s.lock(selectAccountSQL), userID)
}

// readAccount decodes one account row for the given statement.
func (s *S) readAccount(ctx context.Context, db DB, statement, userID string) (api.Account, error) {
	rows, err := db.Query(ctx, statement, userID)
	if err != nil {
		return api.Account{}, err
	}
	defer rows.Close()
	account := api.Account{UserID: userID}
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return api.Account{}, err
		}
		return account, nil
	}
	var available, reserved int64
	if err := rows.Scan(&account.UserID, &available, &reserved, &account.Version); err != nil {
		return api.Account{}, err
	}
	account.AvailableMicrocredits = query.FromInt64(available)
	account.ReservedMicrocredits = query.FromInt64(reserved)
	return account, rows.Err()
}

// Entries pages one user's ledger, newest first.
func (s *S) Entries(ctx context.Context, userID string, entryTypes []string, limit, offset int) ([]api.LedgerEntry, int64, error) {
	where := " WHERE user_id = ?"
	args := []any{userID}
	if len(entryTypes) > 0 {
		clause, extra := query.In("entry_type", len(entryTypes))
		where += " AND " + clause
		args = append(args, extra...)
		args = append(args, query.AnyArgs(entryTypes)...)
	}
	total, err := s.count(ctx, s.sql("SELECT COUNT(*) FROM credit_ledger_entries"+where), args)
	if err != nil {
		return nil, 0, err
	}
	pageArgs := append(append([]any{}, args...), limit, offset)
	rows, err := s.db.Query(ctx, s.sql(selectEntriesSQL+where+" ORDER BY created_at DESC, id DESC LIMIT ? OFFSET ?"), pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []api.LedgerEntry
	for rows.Next() {
		var (
			entry                  api.LedgerEntry
			amount, available, res int64
			created                string
		)
		if err := rows.Scan(&entry.ID, &entry.UserID, &entry.EntryType, &amount, &available, &res,
			&entry.ReferenceKey, &entry.OrderID, &entry.ActorUserID, &entry.Memo, &created); err != nil {
			return nil, 0, err
		}
		entry.AmountMicrocredits = query.FromInt64(amount)
		entry.AvailableAfterMicrocredits = query.FromInt64(available)
		entry.ReservedAfterMicrocredits = query.FromInt64(res)
		entry.CreatedAt, err = query.ParseTime(created)
		if err != nil {
			return nil, 0, err
		}
		out = append(out, entry)
	}
	return out, total, rows.Err()
}

// count runs one COUNT(*) query.
func (s *S) count(ctx context.Context, statement string, args []any) (int64, error) {
	rows, err := s.db.Query(ctx, statement, args...)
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

// Insert stores one order, idempotent on (user_id, idempotency_key).
func (s *S) Insert(ctx context.Context, order api.Order) (api.Order, bool, error) {
	reserved, err := query.Money(order.ReservedMicrocredits)
	if err != nil {
		return api.Order{}, false, err
	}
	limit, err := query.Money(order.ChargeLimitMicrocredits)
	if err != nil {
		return api.Order{}, false, err
	}
	affected, err := s.db.Exec(ctx, s.sql(insertOrderSQL),
		order.ID, order.UserID, order.Capability, order.Status, order.MultiplierBPS,
		query.Bool(order.ChargeLimitSet, string(s.dialect)), limit, reserved,
		order.ProviderReqID, order.IdempotencyKey, order.UncertainReason,
		query.Time(order.CreatedAt), query.Time(order.UpdatedAt),
	)
	if err != nil {
		return api.Order{}, false, err
	}
	if affected == 0 {
		existing, err := s.orderByIdempotency(ctx, order.UserID, order.IdempotencyKey)
		return existing, false, err
	}
	return order, true, nil
}

// Get loads one order; a missing row is the zero value.
func (s *S) Get(ctx context.Context, orderID string) (api.Order, error) {
	rows, err := s.db.Query(ctx, s.sql(selectOrderSQL+" WHERE id = ?"), orderID)
	if err != nil {
		return api.Order{}, err
	}
	return scanOrder(rows)
}

// orderByIdempotency loads the order a replay points at.
func (s *S) orderByIdempotency(ctx context.Context, userID, key string) (api.Order, error) {
	rows, err := s.db.Query(ctx, s.sql(selectOrderSQL+" WHERE user_id = ? AND idempotency_key = ?"), userID, key)
	if err != nil {
		return api.Order{}, err
	}
	return scanOrder(rows)
}

// Update writes one order if its status is still expectedStatus.
func (s *S) Update(ctx context.Context, order api.Order, expectedStatus string) (api.Order, error) {
	actual, err := query.Money(order.ActualMicrocredits)
	if err != nil {
		return api.Order{}, err
	}
	refunded, err := query.Money(order.RefundedMicrocredits)
	if err != nil {
		return api.Order{}, err
	}
	limit, err := query.Money(order.ChargeLimitMicrocredits)
	if err != nil {
		return api.Order{}, err
	}
	affected, err := s.db.Exec(ctx, s.sql(updateOrderSQL),
		order.Status, actual, refunded, order.ProviderReqID, order.UncertainReason,
		order.MultiplierBPS, query.Bool(order.ChargeLimitSet, string(s.dialect)), limit,
		query.Time(order.StartedAt), query.Time(order.SettledAt), query.Time(order.RefundedAt),
		query.Time(order.UpdatedAt), order.ID, expectedStatus,
	)
	if err != nil {
		return api.Order{}, err
	}
	if affected == 0 {
		return api.Order{}, api.ErrIllegalTransition
	}
	return s.Get(ctx, order.ID)
}

// Scan returns in-flight orders at or before the given instant.
func (s *S) Scan(ctx context.Context, statuses []string, updatedBefore time.Time, limit int) ([]api.Order, error) {
	clause, _ := query.In("status", len(statuses))
	args := append(query.AnyArgs(statuses), query.Time(updatedBefore))
	if limit <= 0 {
		limit = 100
	}
	args = append(args, limit)
	rows, err := s.db.Query(ctx, s.sql(selectOrderSQL+" WHERE "+clause+" AND updated_at <= ? ORDER BY updated_at DESC LIMIT ?"), args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []api.Order
	for rows.Next() {
		order, err := scanOrderRow(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, order)
	}
	return out, rows.Err()
}

// ActivePayments counts the in-flight top-ups of one user.
func (s *S) ActivePayments(ctx context.Context, userID string) (int64, error) {
	return s.count(ctx, s.sql("SELECT COUNT(*) FROM payment_orders WHERE user_id = ? AND status = ?"), []any{userID, "pending"})
}

// RecordReconciliation stores one run and its item rows.
func (s *S) RecordReconciliation(ctx context.Context, report api.ReconcileReport) error {
	// One clock read for the whole run: the header and every item share the
	// instant the run was recorded, and a test can pin it.
	at := s.stamp()
	return s.db.Atomic(ctx, func(tx DB) error {
		if _, err := tx.Exec(ctx, s.sql(insertReconciliationRunSQL),
			report.RunID, report.Day, "done", report.Checked, report.Mismatched, at); err != nil {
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
		return nil
	})
}

// PublishBatch stores one redeem batch and its codes atomically.
func (s *S) PublishBatch(ctx context.Context, batch api.RedeemBatch) error {
	amount, err := query.Money(batch.Microcredits)
	if err != nil {
		return err
	}
	return s.db.Atomic(ctx, func(tx DB) error {
		if _, err := tx.Exec(ctx, s.sql(insertBatchSQL),
			batch.ID, batch.CreatedBy, batch.Count, amount, batch.Note, query.Time(batch.CreatedAt)); err != nil {
			return err
		}
		for _, code := range batch.Codes {
			if _, err := tx.Exec(ctx, s.sql(insertCodeSQL),
				batch.ID+"-"+code, batch.ID, code, amount, query.Time(batch.CreatedAt)); err != nil {
				return err
			}
		}
		return nil
	})
}

// ClaimCode marks one code redeemed; the conditional update is the atomic claim.
func (s *S) ClaimCode(ctx context.Context, code, userID string, at time.Time) (big.Int, error) {
	affected, err := s.db.Exec(ctx, s.sql(claimCodeSQL), userID, query.Time(at), code)
	if err != nil {
		return big.Int{}, err
	}
	if affected == 0 {
		rows, queryErr := s.db.Query(ctx, s.sql("SELECT amount_microcredits, redeemed_by FROM redeem_codes WHERE code = ?"), code)
		if queryErr != nil {
			return big.Int{}, queryErr
		}
		defer rows.Close()
		if !rows.Next() {
			return big.Int{}, api.ErrNotFound
		}
		return big.Int{}, api.ErrInvalidRequest
	}
	rows, err := s.db.Query(ctx, s.sql("SELECT amount_microcredits FROM redeem_codes WHERE code = ?"), code)
	if err != nil {
		return big.Int{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return big.Int{}, api.ErrNotFound
	}
	var amount int64
	if err := rows.Scan(&amount); err != nil {
		return big.Int{}, err
	}
	return query.FromInt64(amount), rows.Err()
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
		&product.Currency, &product.Stock, &active); err != nil {
		return api.Product{}, err
	}
	product.Microcredits = query.FromInt64(credited)
	product.Active = active
	return product, rows.Err()
}

// Create stores one checkout, reserving a stock unit in the same transaction.
func (s *S) Create(ctx context.Context, order api.PaymentOrder) (api.PaymentOrder, bool, error) {
	credited, err := query.Money(order.CreditedMicrocredits)
	if err != nil {
		return api.PaymentOrder{}, false, err
	}
	var (
		stored  api.PaymentOrder
		created bool
	)
	err = s.db.Atomic(ctx, func(tx DB) error {
		affected, err := tx.Exec(ctx, s.sql(insertPaymentOrderSQL),
			order.ID, order.UserID, order.ProductID, order.Provider, order.AmountCents,
			order.Currency, order.Status, credited, query.Bool(true, string(s.dialect)),
			order.IdempotencyKey, query.Time(order.CreatedAt), query.Time(order.UpdatedAt),
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			stored, err = s.paymentByIdempotency(ctx, tx, order.UserID, order.IdempotencyKey)
			created = false
			return err
		}
		left, err := tx.Exec(ctx, s.sql(reserveStockSQL), query.Time(order.UpdatedAt), order.ProductID)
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

// Find resolves a provider reference to its payment order.
func (s *S) Find(ctx context.Context, provider, providerOrderID string) (api.PaymentOrder, error) {
	rows, err := s.db.Query(ctx, s.sql(selectPaymentOrderSQL+" WHERE provider = ? AND provider_order_id = ?"), provider, providerOrderID)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	return scanPaymentOrder(rows)
}

// paymentByIdempotency loads the checkout a replay points at.
func (s *S) paymentByIdempotency(ctx context.Context, db DB, userID, key string) (api.PaymentOrder, error) {
	rows, err := db.Query(ctx, s.sql(selectPaymentOrderSQL+" WHERE user_id = ? AND idempotency_key = ?"), userID, key)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	return scanPaymentOrder(rows)
}

// Advance writes one checkout and returns its stock unit when it is released.
func (s *S) Advance(ctx context.Context, order api.PaymentOrder, expectedStatus string) (api.PaymentOrder, error) {
	credited, err := query.Money(order.CreditedMicrocredits)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	var stored api.PaymentOrder
	err = s.db.Atomic(ctx, func(tx DB) error {
		// Lock the payment order row first (payment.go semantics in the old
		// repository): the stock decision below depends on the row read here,
		// so two concurrent closures of the same checkout must not both see
		// "reserved" and both return a unit. SQLite gets the same read without
		// FOR UPDATE.
		rows, err := tx.Query(ctx, s.lock(selectPaymentOrderSQL+" WHERE id = ?"), order.ID)
		if err != nil {
			return err
		}
		previous, err := scanPaymentOrder(rows)
		if err != nil {
			return err
		}
		if previous.ID == "" {
			return api.ErrNotFound
		}
		affected, err := tx.Exec(ctx, s.sql(updatePaymentOrderSQL),
			order.Status, order.ProviderOrderID, credited, query.Bool(order.StockReserved, string(s.dialect)),
			query.Time(order.UpdatedAt), order.ID, expectedStatus,
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrIllegalTransition
		}
		if previous.StockReserved && !order.StockReserved {
			if _, err := tx.Exec(ctx, s.sql(releaseStockSQL), query.Time(order.UpdatedAt), previous.ProductID); err != nil {
				return err
			}
		}
		stored = order
		return nil
	})
	if err != nil {
		return api.PaymentOrder{}, err
	}
	return stored, nil
}

// Lookup resolves a referral code.
func (s *S) Lookup(ctx context.Context, code string) (string, int64, error) {
	rows, err := s.db.Query(ctx, s.sql("SELECT user_id, commission_bps FROM referral_profiles WHERE code = ?"), code)
	if err != nil {
		return "", 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		return "", 0, rows.Err()
	}
	var (
		userID string
		bps    int64
	)
	if err := rows.Scan(&userID, &bps); err != nil {
		return "", 0, err
	}
	return userID, bps, rows.Err()
}

// Bind records one referral binding, idempotent on the referred user.
func (s *S) Bind(ctx context.Context, code, referredUserID string, at time.Time) (string, bool, error) {
	referrer, _, err := s.Lookup(ctx, code)
	if err != nil {
		return "", false, err
	}
	if referrer == "" {
		return "", false, nil
	}
	affected, err := s.db.Exec(ctx, s.sql(insertBindingSQL),
		referrer+"-"+referredUserID, referrer, referredUserID, query.Time(at))
	if err != nil {
		return "", false, err
	}
	return referrer, affected > 0, nil
}

// Record stores one commission row, idempotent on reference_key.
func (s *S) Record(ctx context.Context, commission api.CommissionRequest) (bool, error) {
	base, err := query.Money(commission.BaseMicrocredits)
	if err != nil {
		return false, err
	}
	affected, err := s.db.Exec(ctx, s.sql(insertCommissionSQL),
		commission.ReferenceKey+"-"+commission.OrderID, commission.ReferrerUserID,
		commission.ReferredUserID, commission.OrderID, base, commission.ReferenceKey,
		s.stamp())
	if err != nil {
		return false, err
	}
	return affected > 0, nil
}

// scanOrder reads one order from a rows handle.
func scanOrder(rows Rows) (api.Order, error) {
	defer rows.Close()
	if !rows.Next() {
		return api.Order{}, rows.Err()
	}
	order, err := scanOrderRow(rows)
	if err != nil {
		return api.Order{}, err
	}
	return order, rows.Err()
}

// scanOrderRow decodes the order column list.
func scanOrderRow(rows Rows) (api.Order, error) {
	var (
		order                                     api.Order
		reserved, actual, refunded, limit         int64
		chargeLimitSet                            bool
		started, settled, refundedAt, created, up string
	)
	if err := rows.Scan(&order.ID, &order.UserID, &order.Capability, &order.Status,
		&order.MultiplierBPS, &chargeLimitSet, &limit, &reserved, &actual, &refunded,
		&order.ProviderReqID, &order.IdempotencyKey, &order.UncertainReason,
		&started, &settled, &refundedAt, &created, &up); err != nil {
		return api.Order{}, err
	}
	order.ChargeLimitSet = chargeLimitSet
	order.ChargeLimitMicrocredits = query.FromInt64(limit)
	order.ReservedMicrocredits = query.FromInt64(reserved)
	order.ActualMicrocredits = query.FromInt64(actual)
	order.RefundedMicrocredits = query.FromInt64(refunded)
	var err error
	if order.StartedAt, err = query.ParseTime(started); err != nil {
		return api.Order{}, err
	}
	if order.SettledAt, err = query.ParseTime(settled); err != nil {
		return api.Order{}, err
	}
	if order.RefundedAt, err = query.ParseTime(refundedAt); err != nil {
		return api.Order{}, err
	}
	if order.CreatedAt, err = query.ParseTime(created); err != nil {
		return api.Order{}, err
	}
	if order.UpdatedAt, err = query.ParseTime(up); err != nil {
		return api.Order{}, err
	}
	return order, nil
}

// scanPaymentOrder decodes one payment order row.
func scanPaymentOrder(rows Rows) (api.PaymentOrder, error) {
	defer rows.Close()
	order := api.PaymentOrder{}
	if !rows.Next() {
		return order, rows.Err()
	}
	var (
		credited      int64
		stockReserved bool
		created, up   string
	)
	if err := rows.Scan(&order.ID, &order.UserID, &order.ProductID, &order.Provider,
		&order.ProviderOrderID, &order.AmountCents, &order.Currency, &order.Status,
		&credited, &stockReserved, &order.IdempotencyKey, &created, &up); err != nil {
		return api.PaymentOrder{}, err
	}
	order.CreditedMicrocredits = query.FromInt64(credited)
	order.StockReserved = stockReserved
	var err error
	if order.CreatedAt, err = query.ParseTime(created); err != nil {
		return api.PaymentOrder{}, err
	}
	if order.UpdatedAt, err = query.ParseTime(up); err != nil {
		return api.PaymentOrder{}, err
	}
	return order, rows.Err()
}

// sqlDB adapts *sql.DB to the DB port. Drivers are registered by cmd/, never
// here.
type sqlDB struct {
	conn    *sql.DB
	dialect Dialect
}

// WrapSQL adapts a standard library connection pool to the store port.
func WrapSQL(conn *sql.DB, dialect Dialect) DB { return &sqlDB{conn: conn, dialect: dialect} }

// WrapTx adapts an already-open transaction to the same store port. Its Atomic
// joins the caller's transaction, which lets the task submission compose the
// billing reserve with task, binding and idempotency inserts in one unit.
func WrapTx(tx *sql.Tx, _ Dialect) DB { return &sqlTx{tx: tx} }

func (s *sqlDB) Exec(ctx context.Context, statement string, args ...any) (int64, error) {
	res, err := s.conn.ExecContext(ctx, statement, args...)
	if err != nil {
		return 0, err
	}
	return res.RowsAffected()
}

func (s *sqlDB) Query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.conn.QueryContext(ctx, statement, args...)
}

// Atomic runs fn inside one transaction; the transaction is committed only when
// fn returns nil.
func (s *sqlDB) Atomic(ctx context.Context, fn func(DB) error) error {
	tx, err := s.conn.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	if err := fn(&sqlTx{tx: tx}); err != nil {
		_ = tx.Rollback()
		return err
	}
	return tx.Commit()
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

func (s *sqlTx) Query(ctx context.Context, statement string, args ...any) (Rows, error) {
	return s.tx.QueryContext(ctx, statement, args...)
}

// Atomic inside a transaction simply joins it: the outer transaction is the
// only unit of atomicity.
func (s *sqlTx) Atomic(ctx context.Context, fn func(DB) error) error { return fn(s) }

// The statements below are the store's whole SQL surface. Three rules apply to
// all of them:
//
//  1. Placeholders are portable `?`; Rebind turns them into `$n` for Postgres.
//  2. A row lock is added by lock(), never written into a constant: the same
//     statement must run on SQLite, which has no FOR UPDATE.
//  3. When the arbiter of an INSERT is a PARTIAL unique index, the ON CONFLICT
//     target must repeat that index's predicate (`WHERE <col> <> ”`). Omitting
//     it makes Postgres guess the wrong index and makes SQLite reject the
//     statement outright ("ON CONFLICT clause does not match any PRIMARY KEY or
//     UNIQUE constraint"), which would turn every replay into a driver error
//     instead of `applied=false`. Every idempotency index in 00005_billing.sql
//     is partial for empty keys, so the predicate is spelled out at each site.
const (
	ensureAccountSQL = `INSERT INTO credit_accounts (user_id, available_microcredits, reserved_microcredits, version)
	VALUES (?, 0, 0, 0) ON CONFLICT (user_id) DO NOTHING`

	selectReferenceSQL = `SELECT reference_key FROM credit_ledger_entries WHERE reference_key = ?`

	updateAccountSQL = `UPDATE credit_accounts
	SET available_microcredits = available_microcredits + ?, reserved_microcredits = reserved_microcredits + ?, version = version + 1
	WHERE user_id = ? AND available_microcredits + ? >= 0 AND reserved_microcredits + ? >= 0`

	insertEntrySQL = `INSERT INTO credit_ledger_entries
	(id, user_id, entry_type, amount_microcredits, available_after, reserved_after, reference_key, order_id, actor_user_id, memo, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	selectAccountSQL = `SELECT user_id, available_microcredits, reserved_microcredits, version
	FROM credit_accounts WHERE user_id = ?`

	selectEntriesSQL = `SELECT id, user_id, entry_type, amount_microcredits, available_after, reserved_after,
	reference_key, order_id, actor_user_id, memo, created_at FROM credit_ledger_entries`

	insertOrderSQL = `INSERT INTO billing_orders
	(id, user_id, capability, status, multiplier_basis_points, charge_limit_set, charge_limit_microcredits,
	 reserved_microcredits, provider_req_id, idempotency_key, uncertain_reason, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (user_id, idempotency_key) WHERE idempotency_key <> '' DO NOTHING`

	selectOrderSQL = `SELECT id, user_id, capability, status, multiplier_basis_points, charge_limit_set,
	charge_limit_microcredits, reserved_microcredits, actual_microcredits, refunded_microcredits,
	provider_req_id, idempotency_key, uncertain_reason,
	COALESCE(started_at, ''), COALESCE(settled_at, ''), COALESCE(refunded_at, ''),
	created_at, updated_at FROM billing_orders`

	updateOrderSQL = `UPDATE billing_orders SET status = ?, actual_microcredits = ?, refunded_microcredits = ?,
	provider_req_id = ?, uncertain_reason = ?, multiplier_basis_points = ?, charge_limit_set = ?,
	charge_limit_microcredits = ?, started_at = ?, settled_at = ?, refunded_at = ?, updated_at = ?
	WHERE id = ? AND status = ?`

	insertReconciliationRunSQL = `INSERT INTO payment_reconciliation_runs (id, day, status, checked, mismatched, created_at)
	VALUES (?, ?, ?, ?, ?, ?)`

	insertReconciliationItemSQL = `INSERT INTO payment_reconciliation_items (id, run_id, payment_order_id, kind, detail, created_at)
	VALUES (?, ?, ?, ?, ?, ?)`

	insertBatchSQL = `INSERT INTO redeem_batches (id, created_by, code_count, amount_microcredits, note, created_at)
	VALUES (?, ?, ?, ?, ?, ?)`

	insertCodeSQL = `INSERT INTO redeem_codes (id, batch_id, code, amount_microcredits, created_at)
	VALUES (?, ?, ?, ?, ?)`

	claimCodeSQL = `UPDATE redeem_codes SET redeemed_by = ?, redeemed_at = ?
	WHERE code = ? AND redeemed_by = ''`

	selectProductSQL = `SELECT id, name, amount_microcredits, price_cents, currency, stock, active
	FROM topup_products WHERE id = ?`

	insertPaymentOrderSQL = `INSERT INTO payment_orders
	(id, user_id, product_id, provider, amount_cents, currency, status, credited_microcredits,
	 stock_reserved, idempotency_key, created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (user_id, idempotency_key) WHERE idempotency_key <> '' DO NOTHING`

	selectPaymentOrderSQL = `SELECT id, user_id, product_id, provider, provider_order_id, amount_cents,
	currency, status, credited_microcredits, stock_reserved, idempotency_key, created_at, updated_at
	FROM payment_orders`

	updatePaymentOrderSQL = `UPDATE payment_orders SET status = ?, provider_order_id = ?, credited_microcredits = ?,
	stock_reserved = ?, updated_at = ? WHERE id = ? AND status = ?`

	reserveStockSQL = `UPDATE topup_products SET stock = stock - 1, updated_at = ?
	WHERE id = ? AND active = TRUE AND stock > 0`

	releaseStockSQL = `UPDATE topup_products SET stock = stock + 1, updated_at = ? WHERE id = ?`

	insertBindingSQL = `INSERT INTO referral_bindings (id, referrer_user_id, referred_user_id, created_at)
	VALUES (?, ?, ?, ?) ON CONFLICT (referred_user_id) DO NOTHING`

	insertCommissionSQL = `INSERT INTO referral_commissions
	(id, referrer_user_id, referred_user_id, order_id, amount_microcredits, reference_key, created_at)
	VALUES (?, ?, ?, ?, ?, ?, ?) ON CONFLICT (reference_key) WHERE reference_key <> '' DO NOTHING`
)
