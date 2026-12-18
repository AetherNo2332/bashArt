// Package store is the SQL persistence adapter of capability/payment. It owns
// the five payment tables (topup_products, payment_orders,
// payment_notifications, payment_reconciliation_runs/items) and speaks the
// neutral foundation/tx DB port, so the SQL logic is testable without a live
// database. Concurrency safety comes from the schema's unique indexes
// (reference key, (user_id, idempotency_key), provider event id), from the
// Postgres row locks the two read-then-conditional-write paths take, and from
// row arithmetic inside one transaction — never from a process mutex.
//
// Dialect text rules live in foundation/sqltext; store-specific dialect rules
// live in store/internal/query and are asserted for both dialects.
package store

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strings"
	"time"

	"bashart/backend/capability/payment/api"
	"bashart/backend/capability/payment/store/internal/query"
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

// Deps is the store's complete dependency statement. DB is the neutral
// foundation/tx persistence port; this store's WrapSQL adapter implements it.
type Deps struct {
	DB tx.DB
	// Dialect selects the placeholder and boolean rules. Empty defaults to
	// Postgres.
	Dialect Dialect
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
	dialect  Dialect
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
	// ErrUnknownDialect is returned for a dialect the store cannot speak.
	ErrUnknownDialect = errors.New("payment/store: Deps.Dialect must be postgres or sqlite")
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
	location := deps.Location
	if location == nil {
		location = time.UTC
	}
	return &S{db: deps.DB, dialect: dialect, now: deps.Now, location: location}, nil
}

// sql rebinds one statement for the configured dialect.
func (s *S) sql(statement string) string { return sqltext.Rebind(statement, string(s.dialect)) }

// lock renders the statement of a critical read: rebound placeholders plus, on
// Postgres, the row-lock clause. SQLite never receives FOR UPDATE: it has no
// row locks and its write transaction already serializes.
func (s *S) lock(statement string) string {
	return query.LockRow(statement, string(s.dialect))
}

// stamp encodes one timestamp the store mints itself with the injected clock.
func (s *S) stamp() string { return query.Time(s.now()) }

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
		&product.Kind, &product.StorageBytes, &product.StorageDays, &product.PerUserLimit); err != nil {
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
			order.ID, order.UserID, order.ProductID, order.Provider, order.AmountCents,
			order.Currency, order.Status, credited, query.Bool(true, string(s.dialect)),
			order.IdempotencyKey, query.Time(order.CreatedAt), query.Time(order.UpdatedAt),
			order.TradeNo, order.PaidCents, order.PayURL,
			query.Time(order.PaidAt), query.Time(order.CreditedAt),
		)
		if err != nil {
			return err
		}
		if affected == 0 {
			stored, err = s.paymentByIdempotency(ctx, tx, order.UserID, order.IdempotencyKey)
			created = false
			return err
		}
		left, err := tx.Exec(ctx, s.sql(reserveStockSQL), query.Time(order.UpdatedAt), order.ProductID,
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
	rows, err := tx.Query(ctx, s.lock("SELECT id FROM topup_products WHERE id = ?"), productID)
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
	credited, err := query.Money(order.CreditedMicrocredits)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	// Lock the payment order row first: the stock decision below depends on
	// the row read here, so two concurrent closures of the same checkout
	// must not both see "reserved" and both return a unit. SQLite gets the
	// same read without FOR UPDATE.
	rows, err := tx.Query(ctx, s.lock(selectPaymentOrderSQL+" WHERE id = ?"), order.ID)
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
		order.Status, order.ProviderOrderID, credited, query.Bool(order.StockReserved, string(s.dialect)),
		query.Time(order.UpdatedAt), order.TradeNo, order.PaidCents, order.PayURL,
		query.Time(order.PaidAt), query.Time(order.CreditedAt),
		order.ID, expectedStatus,
	)
	if err != nil {
		return api.PaymentOrder{}, err
	}
	if affected == 0 {
		return api.PaymentOrder{}, api.ErrIllegalTransition
	}
	if previous.StockReserved && !order.StockReserved {
		if _, err := tx.Exec(ctx, s.sql(releaseStockSQL), query.Time(order.UpdatedAt), previous.ProductID); err != nil {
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

// RecordReconciliation stores one run and its item rows. The day is the run
// key: a repeated reconciliation of the same day deletes that day's old item
// rows and upserts the run header in one transaction, so the unique day index
// is never a collision and the stored report is always the latest one.
func (s *S) RecordReconciliation(ctx context.Context, report api.ReconcileReport) error {
	return s.RecordReconciliationThen(ctx, report, nil)
}

// RecordReconciliationThen is RecordReconciliation with a callback run last
// inside the same transaction, after the run header and its item rows. A
// callback error rolls the header, the items and the callback's own rows back
// together, so a failed audit append never leaves a stored run behind.
func (s *S) RecordReconciliationThen(ctx context.Context, report api.ReconcileReport, then func(tx.Tx) error) error {
	at := s.stamp()
	return s.db.Atomic(ctx, func(tx tx.Tx) error {
		return s.recordReconciliationTx(ctx, tx, report, at, then)
	})
}

// recordReconciliationTx is the one run-writing body: the day lock, the old
// item rows of the day, the upserted header and the new item rows, then the
// caller's callback on the same transaction.
func (s *S) recordReconciliationTx(ctx context.Context, tx tx.Tx, report api.ReconcileReport, at string, then func(tx.Tx) error) error {
	if err := s.lockReconciliationDay(ctx, tx, report.Day); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, s.sql(deleteReconciliationItemsSQL), report.Day); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, s.sql(upsertReconciliationRunSQL),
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
	if then != nil {
		return then(tx)
	}
	return nil
}

// lockReconciliationDay serializes concurrent same-day RecordReconciliation
// transactions on PostgreSQL with a transaction-scoped advisory lock. SQLite
// has a single writer per database, which already serializes these
// transactions.
func (s *S) lockReconciliationDay(ctx context.Context, tx tx.Tx, day string) error {
	if s.dialect != Postgres {
		return nil
	}
	rows, err := tx.Query(ctx, s.sql(`SELECT pg_advisory_xact_lock(hashtext('bashart:payment:reconciliation:' || ?))`), day)
	if err != nil {
		return err
	}
	defer rows.Close()
	for rows.Next() {
	}
	return rows.Err()
}

// The statements below are the store's whole SQL surface. Placeholders are
// portable `?`; Rebind turns them into `$n` for Postgres. A row lock is added
// by lock(), never written into a constant. Every idempotency index here is
// partial for empty keys, so the ON CONFLICT target repeats that predicate.
const (
	selectProductSQL = `SELECT id, name, amount_microcredits, price_cents, currency, stock, active,
	kind, storage_bytes, storage_days, per_user_limit
	FROM topup_products WHERE id = ?`

	insertPaymentOrderSQL = `INSERT INTO payment_orders
	(id, user_id, product_id, provider, amount_cents, currency, status, credited_microcredits,
	 stock_reserved, idempotency_key, created_at, updated_at, trade_no, paid_cents, pay_url, paid_at, credited_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (user_id, idempotency_key) WHERE idempotency_key <> '' DO NOTHING`

	selectPaymentOrderSQL = `SELECT id, user_id, product_id, provider, provider_order_id, amount_cents,
	currency, status, credited_microcredits, stock_reserved, idempotency_key, created_at, updated_at,
	trade_no, paid_cents, pay_url, paid_at, credited_at
	FROM payment_orders`

	updatePaymentOrderSQL = `UPDATE payment_orders SET status = ?, provider_order_id = ?, credited_microcredits = ?,
	stock_reserved = ?, updated_at = ?, trade_no = ?, paid_cents = ?, pay_url = ?,
	paid_at = ?, credited_at = ? WHERE id = ? AND status = ?`

	reserveStockSQL = `UPDATE topup_products SET stock = stock - 1, updated_at = ?
	WHERE id = ? AND active = TRUE AND stock > 0
	  AND (per_user_limit <= 0 OR (
	    SELECT COUNT(*) FROM payment_orders
	    WHERE user_id = ? AND product_id = ? AND status NOT IN ('closed', 'failed') AND id <> ?
	  ) < per_user_limit)`

	releaseStockSQL = `UPDATE topup_products SET stock = stock + 1, updated_at = ? WHERE id = ?`

	deleteReconciliationItemsSQL = `DELETE FROM payment_reconciliation_items
	WHERE run_id IN (SELECT id FROM payment_reconciliation_runs WHERE day = ?)`

	upsertReconciliationRunSQL = `INSERT INTO payment_reconciliation_runs (id, day, status, checked, mismatched, created_at)
	VALUES (?, ?, ?, ?, ?, ?)
	ON CONFLICT (day) DO UPDATE SET id = excluded.id, status = excluded.status,
	checked = excluded.checked, mismatched = excluded.mismatched, created_at = excluded.created_at`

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
		order         api.PaymentOrder
		credited      int64
		stockReserved bool
		created, up   string
		paidAt        string
		creditedAt    string
	)
	if err := rows.Scan(&order.ID, &order.UserID, &order.ProductID, &order.Provider,
		&order.ProviderOrderID, &order.AmountCents, &order.Currency, &order.Status,
		&credited, &stockReserved, &order.IdempotencyKey, &created, &up,
		&order.TradeNo, &order.PaidCents, &order.PayURL, &paidAt, &creditedAt); err != nil {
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
	if order.PaidAt, err = query.ParseTime(paidAt); err != nil {
		return api.PaymentOrder{}, err
	}
	if order.CreditedAt, err = query.ParseTime(creditedAt); err != nil {
		return api.PaymentOrder{}, err
	}
	return order, nil
}

// isUniqueViolation recognises the two drivers' unique-constraint errors
// without importing either driver: modernc/sqlite says "UNIQUE constraint
// failed", pgx reports the SQLSTATE 23505 text.
func isUniqueViolation(err error) bool {
	if err == nil {
		return false
	}
	msg := err.Error()
	return strings.Contains(msg, "UNIQUE constraint failed") ||
		strings.Contains(msg, "duplicate key value violates unique constraint") ||
		strings.Contains(msg, "SQLSTATE 23505")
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
