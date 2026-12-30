// Package store is the SQL persistence adapter of capability/billing. It owns
// every write path of the capability and speaks the neutral foundation/tx DB
// port, so the SQL logic is testable without a live database. Concurrency
// safety comes from the schema's unique indexes (reference_key,
// (user_id, idempotency_key), redeem_codes.code_hash), from the Postgres row locks
// the two read-then-conditional-write paths take, and from row arithmetic
// inside one transaction — never from a process mutex. Affiliate tables live in
// capability/affiliate/store.
//
// Dialect rules (placeholder rebinding, row locks, boolean/time codec) live in
// foundation/sqldb and are carried by the injected handle; store/sqlite_test.go
// runs the whole port against a real migrated SQLite database so a statement
// that only works on one engine fails the build.
package store

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/capability/billing/pricing"
	"bashart/backend/capability/billing/store/internal/query"
	idgen "bashart/backend/foundation/id"
	"bashart/backend/foundation/sqldb"
	"bashart/backend/foundation/tx"
)

// Rows is the neutral row cursor (satisfied by *sql.Rows).
type Rows = tx.Rows

// Deps is the store's complete dependency statement. DB is the neutral
// foundation/tx persistence port (injected as a foundation/sqldb handle).
type Deps struct {
	// Now is the injected wall clock. Every timestamp the store mints itself
	// (a reconciliation run and its items, a commission row) is read from it, so
	// a test can pin those rows and a replay is byte-identical. New refuses a
	// nil clock instead of falling back to the process clock.
	Now func() time.Time
	// Location is the business-day timezone used by PaidOn. Nil means UTC, the
	// original standalone-store meaning.
	Location *time.Location
	DB       tx.DB
}

// S is the billing store. It implements the ledger, order, patrol, shop and
// payment ports; the backoff KV and the payment gateway are external adapters
// injected by assembly/.
type S struct {
	db       tx.DB
	now      func() time.Time
	location *time.Location
}

var (
	// ErrMissingDB is returned when the store is built without a database port.
	ErrMissingDB = errors.New("billing/store: Deps.DB is required")
	// ErrMissingClock is returned when the store is built without a clock: the
	// store never falls back to time.Now, so a missing wall clock is a wiring
	// mistake caught by New, not a nondeterministic row later.
	ErrMissingClock = errors.New("billing/store: Deps.Now is required")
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

// Apply appends one ledger entry and moves the account in one transaction.
func (s *S) Apply(ctx context.Context, entry api.LedgerEntry, availableDelta, reservedDelta int64) (api.Account, bool, error) {
	return s.ApplyThen(ctx, entry, availableDelta, reservedDelta, nil)
}

// ApplyThen is Apply with a governance callback executed as the last step of
// the same transaction, and only when the movement actually landed. A callback
// error rolls the ledger row and the account update back together.
func (s *S) ApplyThen(ctx context.Context, entry api.LedgerEntry, availableDelta, reservedDelta int64, then func(tx.Tx) error) (api.Account, bool, error) {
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
	err = s.db.Atomic(ctx, func(tx tx.Tx) error {
		var applyErr error
		account, applied, applyErr = s.applyEntryTx(ctx, tx, entry, amount, available, reserved)
		if applyErr != nil {
			return applyErr
		}
		if applied && then != nil {
			return then(tx)
		}
		return nil
	})
	if err != nil {
		return api.Account{}, false, err
	}
	return account, applied, nil
}

// ReverseThen appends one negative reversal movement and deducts it from the
// available balance in one transaction. The probe of the stored reference key
// runs inside the locked account transaction: a same-body replay returns the
// current account with applied=false and never runs the callback; a different
// body returns ErrReferenceKeyConflict before any row is written. An
// insufficient balance refuses the whole write, so no ledger row, no audit row
// and no account change survives. The governance callback runs after the
// movement lands, inside the same transaction.
func (s *S) ReverseThen(ctx context.Context, entry api.LedgerEntry, availableDelta, reservedDelta int64, then func(tx.Tx) error) (api.Account, bool, error) {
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
	err = s.db.Atomic(ctx, func(tx tx.Tx) error {
		var applyErr error
		account, applied, applyErr = s.applyReversalTx(ctx, tx, entry, amount, available, reserved)
		if applyErr != nil {
			return applyErr
		}
		if applied && then != nil {
			return then(tx)
		}
		return nil
	})
	if err != nil {
		return api.Account{}, false, err
	}
	return account, applied, nil
}

// applyReversalTx is the reversal ledger landing point, the negative sibling
// of applyEntryTx. It takes the account row lock, judges the reference key
// against the stored row, then applies the conditional deduction. The stored
// snapshot is computed from the locked row, so it stays exact without a second
// read.
func (s *S) applyReversalTx(ctx context.Context, tx tx.Tx, entry api.LedgerEntry, amount, available, reserved int64) (api.Account, bool, error) {
	if _, err := tx.Exec(ctx, s.sql(ensureAccountSQL), entry.UserID); err != nil {
		return api.Account{}, false, err
	}
	current, err := s.lockedAccount(ctx, tx, entry.UserID)
	if err != nil {
		return api.Account{}, false, err
	}
	existing, err := s.probeReversal(ctx, tx, entry.ReferenceKey)
	if err != nil {
		return api.Account{}, false, err
	}
	if existing != nil {
		if existing.UserID != entry.UserID || existing.OrderID != entry.OrderID ||
			existing.AmountMicrocredits != entry.AmountMicrocredits {
			return api.Account{}, false, api.ErrReferenceKeyConflict
		}
		return current, false, nil
	}
	// Fail closed before the conditional update: a balance that cannot cover
	// the whole reversal leaves no ledger row, no audit entry and no account
	// change. The update's WHERE clause is the second guard against a negative
	// balance.
	if current.AvailableMicrocredits < entry.AmountMicrocredits {
		return api.Account{}, false, api.ErrInsufficientCredits
	}
	affected, err := tx.Exec(ctx, s.sql(updateAccountSQL), available, reserved, entry.UserID, available, reserved)
	if err != nil {
		return api.Account{}, false, err
	}
	if affected == 0 {
		return api.Account{}, false, api.ErrInsufficientCredits
	}
	availableMicro, err := pricing.CheckedAdd(current.AvailableMicrocredits, available)
	if err != nil {
		return api.Account{}, false, err
	}
	reservedMicro, err := pricing.CheckedAdd(current.ReservedMicrocredits, reserved)
	if err != nil {
		return api.Account{}, false, err
	}
	account := api.Account{
		UserID:                entry.UserID,
		AvailableMicrocredits: availableMicro,
		ReservedMicrocredits:  reservedMicro,
		Version:               current.Version + 1,
	}
	seq, err := s.nextEntrySeq(ctx, tx, entry.UserID)
	if err != nil {
		return api.Account{}, false, err
	}
	if _, err := tx.Exec(ctx, s.sql(insertEntrySQL),
		entry.ID, entry.UserID, entry.EntryType, amount, account.AvailableMicrocredits,
		account.ReservedMicrocredits,
		entry.ReferenceKey, entry.OrderID, entry.ActorUserID, entry.Memo, sqldb.TimeText(entry.CreatedAt),
		available, reserved, seq,
	); err != nil {
		return api.Account{}, false, err
	}
	return account, true, nil
}

// probeReversal reads the stored reversal body for one reference key. A nil
// entry means no row carries the key yet; an error aborts the transaction.
func (s *S) probeReversal(ctx context.Context, tx tx.Tx, referenceKey string) (*api.LedgerEntry, error) {
	rows, err := tx.Query(ctx, s.sql(selectReversalReferenceSQL), referenceKey)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return nil, err
		}
		return nil, nil
	}
	var existing api.LedgerEntry
	if err := rows.Scan(&existing.UserID, &existing.OrderID, &existing.AmountMicrocredits); err != nil {
		return nil, err
	}
	return &existing, rows.Err()
}

// the transaction of Apply or of Orders.CommitNew / Orders.CommitTransition. It
// takes the account row lock before reading anything else: on Postgres this is
// the serialization point of every movement of one account, so the reference
// applyEntryTx is the single ledger landing point, run on the caller's handle:
// the transaction of Apply or of Orders.CommitNew / Orders.CommitTransition. It
// takes the account row lock before reading anything else: on Postgres this is
// the serialization point of every movement of one account, so the reference
// probe cannot go stale between the check and the conditional update. The
// locked snapshot is the one the movement is computed from, which is why the
// snapshots written to the entry are exact without a second round trip. SQLite
// runs the same read without FOR UPDATE and is serialized by its write
// transaction instead. The applied deltas and the per-user entry_seq are
// stored on the row.
func (s *S) applyEntryTx(ctx context.Context, tx tx.Tx, entry api.LedgerEntry, amount, available, reserved int64) (api.Account, bool, error) {
	if _, err := tx.Exec(ctx, s.sql(ensureAccountSQL), entry.UserID); err != nil {
		return api.Account{}, false, err
	}
	current, err := s.lockedAccount(ctx, tx, entry.UserID)
	if err != nil {
		return api.Account{}, false, err
	}
	seen, err := tx.Query(ctx, s.sql(selectReferenceSQL), entry.ReferenceKey)
	if err != nil {
		return api.Account{}, false, err
	}
	duplicate := seen.Next()
	if err := seen.Err(); err != nil {
		seen.Close()
		return api.Account{}, false, err
	}
	seen.Close()
	if duplicate {
		return current, false, nil
	}
	affected, err := tx.Exec(ctx, s.sql(updateAccountSQL), available, reserved, entry.UserID, available, reserved)
	if err != nil {
		return api.Account{}, false, err
	}
	if affected == 0 {
		return api.Account{}, false, api.ErrInsufficientCredits
	}
	// The row lock above makes this arithmetic exact: no other writer can
	// move the row between the locked read and this update. The sums are
	// checked fail-closed; an overflow/underflow aborts the movement instead
	// of wrapping the balance around.
	availableMicro, err := pricing.CheckedAdd(current.AvailableMicrocredits, available)
	if err != nil {
		return api.Account{}, false, err
	}
	reservedMicro, err := pricing.CheckedAdd(current.ReservedMicrocredits, reserved)
	if err != nil {
		return api.Account{}, false, err
	}
	account := api.Account{
		UserID:                entry.UserID,
		AvailableMicrocredits: availableMicro,
		ReservedMicrocredits:  reservedMicro,
		Version:               current.Version + 1,
	}
	// Allocate the next per-user ledger sequence. This runs after the account
	// row is locked (Postgres) and after the first write of the transaction
	// (SQLite), so no other writer for this user can allocate the same number.
	// created_at (variable-width TEXT) and UUIDv7 ids (random within one
	// millisecond) cannot order two rows written in this transaction; entry_seq
	// is the explicit order Entries pages by.
	seq, err := s.nextEntrySeq(ctx, tx, entry.UserID)
	if err != nil {
		return api.Account{}, false, err
	}
	if _, err := tx.Exec(ctx, s.sql(insertEntrySQL),
		entry.ID, entry.UserID, entry.EntryType, amount, account.AvailableMicrocredits,
		account.ReservedMicrocredits,
		entry.ReferenceKey, entry.OrderID, entry.ActorUserID, entry.Memo, sqldb.TimeText(entry.CreatedAt),
		available, reserved, seq,
	); err != nil {
		return api.Account{}, false, err
	}
	return account, true, nil
}

// nextEntrySeq allocates the next per-user ledger sequence inside the
// movement's transaction: COALESCE(MAX(entry_seq), 0) + 1 over that user's rows.
// The caller already holds the account row lock, so per-user writers serialise
// and the sequence is monotonic and gap-free per committed row.
func (s *S) nextEntrySeq(ctx context.Context, tx tx.Tx, userID string) (int64, error) {
	rows, err := tx.Query(ctx, s.sql(nextEntrySeqSQL), userID)
	if err != nil {
		return 0, err
	}
	defer rows.Close()
	if !rows.Next() {
		if err := rows.Err(); err != nil {
			return 0, err
		}
		return 0, fmt.Errorf("billing/store: no entry_seq row for user %s", userID)
	}
	var seq int64
	if err := rows.Scan(&seq); err != nil {
		return 0, err
	}
	return seq, rows.Err()
}

// Account returns the current balance snapshot.
func (s *S) Account(ctx context.Context, userID string) (api.Account, error) {
	return s.account(ctx, s.db, userID)
}

// account reads one account row inside the given handle.
func (s *S) account(ctx context.Context, db tx.Tx, userID string) (api.Account, error) {
	return s.readAccount(ctx, db, s.sql(selectAccountSQL), userID)
}

// lockedAccount reads and locks one account row: the critical read of Apply.
func (s *S) lockedAccount(ctx context.Context, db tx.Tx, userID string) (api.Account, error) {
	return s.readAccount(ctx, db, selectAccountSQL+sqldb.LockRow(selectAccountSQL, sqldb.DialectOf(db)), userID)
}

// readAccount decodes one account row for the given statement.
func (s *S) readAccount(ctx context.Context, db tx.Tx, statement, userID string) (api.Account, error) {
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
	account.AvailableMicrocredits = available
	account.ReservedMicrocredits = reserved
	return account, rows.Err()
}

// Entries pages one user's ledger, newest first. The order is the explicit
// per-user entry_seq: created_at is variable-width TEXT and same-millisecond
// UUIDv7 ids are random, so neither is an ordering key (settle and its
// settle-refund share one created_at). created_at/id stay as tie-breaks for
// legacy rows that carry entry_seq 0.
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
	rows, err := s.db.Query(ctx, s.sql(selectEntriesSQL+where+" ORDER BY entry_seq DESC, created_at DESC, id DESC LIMIT ? OFFSET ?"), pageArgs...)
	if err != nil {
		return nil, 0, err
	}
	defer rows.Close()
	var out []api.LedgerEntry
	for rows.Next() {
		entry, scanErr := scanLedgerEntryRow(rows)
		if scanErr != nil {
			return nil, 0, scanErr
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
	affected, err := s.insertOrder(ctx, s.db, order)
	if err != nil {
		return api.Order{}, false, err
	}
	if affected == 0 {
		existing, err := s.orderByIdempotency(ctx, s.db, order.UserID, order.IdempotencyKey)
		return existing, false, err
	}
	return order, true, nil
}

// insertOrder runs the guarded INSERT on one handle. A zero affected count
// means the partial unique (user_id, idempotency_key) index already owns the
// row, so the caller reads the stored order instead.
func (s *S) insertOrder(ctx context.Context, db tx.Tx, order api.Order) (int64, error) {
	reserved, err := query.Money(order.ReservedMicrocredits)
	if err != nil {
		return 0, err
	}
	limit, err := query.Money(order.ChargeLimitMicrocredits)
	if err != nil {
		return 0, err
	}
	currencyRate, err := query.Money(order.CurrencyRateMicrocredits)
	if err != nil {
		return 0, err
	}
	inputPrice, err := query.Money(order.InputTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	outputPrice, err := query.Money(order.OutputTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	cachedPrice, err := query.Money(order.CachedTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	cacheWritePrice, err := query.Money(order.CacheWriteTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	unitPrice, err := query.Money(order.UnitPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	costInput, err := query.MoneyPtr(order.CostInputTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	costOutput, err := query.MoneyPtr(order.CostOutputTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	costCached, err := query.MoneyPtr(order.CostCachedTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	costCacheWrite, err := query.MoneyPtr(order.CostCacheWriteTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	costUnit, err := query.MoneyPtr(order.CostUnitPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	costRate, err := query.MoneyPtr(order.CostCurrencyRateMicrocredits)
	if err != nil {
		return 0, err
	}
	return db.Exec(ctx, s.sql(insertOrderSQL),
		order.ID, order.UserID, order.Capability, order.ModelKey, order.LogicalModelID,
		order.ChannelID, order.ChannelModelID, order.Quantity, order.ActualQuantity, order.Status,
		order.BillingMode, sqldb.BoolArg(order.UsageAvailable, sqldb.DialectOf(s.db)),
		order.MultiplierBPS,
		sqldb.BoolArg(order.ChargeLimitSet, sqldb.DialectOf(s.db)), limit, reserved,
		order.ProviderReqID, order.IdempotencyKey, order.UncertainReason,
		order.RefundIdempotencyKey,
		order.PriceTierID, order.PriceTierVersion, order.UserGroup, order.PriceCurrency, currencyRate,
		order.VideoFormulaTokens, order.ReferenceVideoDurationMillis, order.ReferenceVideoPixels,
		inputPrice, outputPrice, cachedPrice, cacheWritePrice, unitPrice,
		costInput, costOutput, costCached, costCacheWrite, costUnit, order.CostCurrency, costRate,
		order.InputTokens, order.OutputTokens, order.CachedTokens, order.CacheWriteTokens, order.ActualDurationMillis,
		sqldb.TimeText(order.CreatedAt), sqldb.TimeText(order.UpdatedAt),
	)
}

// Get loads one order; a missing row is the zero value.
func (s *S) Get(ctx context.Context, orderID string) (api.Order, error) {
	return s.getOrder(ctx, s.db, orderID)
}

// getOrder reads one order through the given handle: the pool for a plain Get,
// or a commit's transaction so the returned snapshot is the one it wrote.
func (s *S) getOrder(ctx context.Context, db tx.Tx, orderID string) (api.Order, error) {
	rows, err := db.Query(ctx, s.sql(selectOrderSQL+" WHERE id = ?"), orderID)
	if err != nil {
		return api.Order{}, err
	}
	return scanOrder(rows)
}

// orderByIdempotency loads the order a replay points at through the given handle.
func (s *S) orderByIdempotency(ctx context.Context, db tx.Tx, userID, key string) (api.Order, error) {
	rows, err := db.Query(ctx, s.sql(selectOrderSQL+" WHERE user_id = ? AND idempotency_key = ?"), userID, key)
	if err != nil {
		return api.Order{}, err
	}
	return scanOrder(rows)
}

// GetByIDs reads the orders for the normalized ids in one batch. Unknown ids
// are omitted; the caller aligns the returned rows to the requested ids.
func (s *S) GetByIDs(ctx context.Context, ids []string) ([]api.Order, error) {
	if len(ids) == 0 {
		return []api.Order{}, nil
	}
	clause, _ := query.In("id", len(ids))
	rows, err := s.db.Query(ctx, s.sql(selectOrderSQL+" WHERE "+clause+" ORDER BY created_at DESC, id DESC"), query.AnyArgs(ids)...)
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

// Update writes one order if its status is still expectedStatus.
func (s *S) Update(ctx context.Context, order api.Order, expectedStatus string) (api.Order, error) {
	affected, err := s.updateOrder(ctx, s.db, order, expectedStatus)
	if err != nil {
		return api.Order{}, err
	}
	if affected == 0 {
		return api.Order{}, api.ErrIllegalTransition
	}
	return s.Get(ctx, order.ID)
}

// updateOrder runs the status-guarded UPDATE on one handle. A zero affected
// count means the row is no longer in expectedStatus.
func (s *S) updateOrder(ctx context.Context, db tx.Tx, order api.Order, expectedStatus string) (int64, error) {
	actual, err := query.Money(order.ActualMicrocredits)
	if err != nil {
		return 0, err
	}
	refunded, err := query.Money(order.RefundedMicrocredits)
	if err != nil {
		return 0, err
	}
	limit, err := query.Money(order.ChargeLimitMicrocredits)
	if err != nil {
		return 0, err
	}
	currencyRate, err := query.Money(order.CurrencyRateMicrocredits)
	if err != nil {
		return 0, err
	}
	inputPrice, err := query.Money(order.InputTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	outputPrice, err := query.Money(order.OutputTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	cachedPrice, err := query.Money(order.CachedTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	cacheWritePrice, err := query.Money(order.CacheWriteTokenPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	unitPrice, err := query.Money(order.UnitPriceMicrocredits)
	if err != nil {
		return 0, err
	}
	return db.Exec(ctx, s.sql(updateOrderSQL),
		order.Status, order.ActualQuantity, order.BillingMode, sqldb.BoolArg(order.UsageAvailable, sqldb.DialectOf(s.db)),
		actual, refunded,
		order.InputTokens, order.OutputTokens, order.CachedTokens, order.CacheWriteTokens, order.ActualDurationMillis,
		order.ProviderReqID, order.UncertainReason, order.RefundIdempotencyKey,
		order.MultiplierBPS, sqldb.BoolArg(order.ChargeLimitSet, sqldb.DialectOf(s.db)), limit,
		order.PriceTierID, order.PriceTierVersion, order.UserGroup, order.PriceCurrency, currencyRate,
		order.VideoFormulaTokens, order.ReferenceVideoDurationMillis, order.ReferenceVideoPixels,
		inputPrice, outputPrice, cachedPrice, cacheWritePrice, unitPrice,
		sqldb.TimeText(order.StartedAt), sqldb.TimeText(order.SettledAt), sqldb.TimeText(order.RefundedAt),
		sqldb.TimeText(order.UpdatedAt), order.ID, expectedStatus,
	)
}

// CommitNew inserts one order and applies its ledger entries in one
// transaction. The row and every movement commit together; a failed entry
// rolls the insert back. A replay of (user_id, idempotency_key) returns the
// stored order with created=false and applies no entry.
func (s *S) CommitNew(ctx context.Context, order api.Order, entries []api.LedgerEntry) (api.Order, bool, error) {
	return s.CommitNewThen(ctx, order, entries, nil)
}

// CommitNewThen is CommitNew with a callback run last inside the same
// transaction. A replay (created=false) performs no write and runs no callback.
func (s *S) CommitNewThen(ctx context.Context, order api.Order, entries []api.LedgerEntry, then func(tx.Tx) error) (api.Order, bool, error) {
	var (
		stored  api.Order
		created bool
	)
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		affected, err := s.insertOrder(ctx, tx, order)
		if err != nil {
			return err
		}
		if affected == 0 {
			stored, err = s.orderByIdempotency(ctx, tx, order.UserID, order.IdempotencyKey)
			created = false
			return err
		}
		if err := s.applyEntries(ctx, tx, order, entries); err != nil {
			return err
		}
		stored, created = order, true
		if then != nil {
			return then(tx)
		}
		return nil
	})
	if err != nil {
		return api.Order{}, false, err
	}
	return stored, created, nil
}

// CommitTransition conditionally writes one order and applies its ledger
// entries in the same transaction. The status-guarded UPDATE runs first: zero
// affected rows means a concurrent writer moved the order, so the transaction
// is rolled back with ErrIllegalTransition and no ledger entry is applied. A
// failing entry rolls the order write back too.
func (s *S) CommitTransition(ctx context.Context, currentStatus string, order api.Order, entries []api.LedgerEntry) (api.Order, error) {
	return s.CommitTransitionThen(ctx, currentStatus, order, entries, nil)
}

// CommitTransitionThen is CommitTransition with a callback run last inside the
// same transaction. The callback sees the conditional UPDATE and every ledger
// row already applied; an error rolls all of it back.
func (s *S) CommitTransitionThen(ctx context.Context, currentStatus string, order api.Order, entries []api.LedgerEntry, then func(tx.Tx) error) (api.Order, error) {
	var stored api.Order
	err := s.db.Atomic(ctx, func(tx tx.Tx) error {
		affected, err := s.updateOrder(ctx, tx, order, currentStatus)
		if err != nil {
			return err
		}
		if affected == 0 {
			return api.ErrIllegalTransition
		}
		if err := s.applyEntries(ctx, tx, order, entries); err != nil {
			return err
		}
		stored, err = s.getOrder(ctx, tx, order.ID)
		if err != nil {
			return err
		}
		if then != nil {
			return then(tx)
		}
		return err
	})
	if err != nil {
		return api.Order{}, err
	}
	return stored, nil
}

// applyEntries lands every movement of a commit on the transaction handle. A
// duplicate reference key is an error here: the order write is about to commit
// and skipping its money movement would recreate the half-account this commit
// exists to prevent.
func (s *S) applyEntries(ctx context.Context, tx tx.Tx, order api.Order, entries []api.LedgerEntry) error {
	for _, entry := range entries {
		if entry.UserID != order.UserID || entry.OrderID != order.ID {
			return fmt.Errorf("billing/store: ledger entry %s (%s/%s) does not belong to order %s of user %s",
				entry.ID, entry.UserID, entry.OrderID, order.ID, order.UserID)
		}
		amount, err := query.Money(entry.AmountMicrocredits)
		if err != nil {
			return err
		}
		available, err := query.Money(entry.AvailableDeltaMicrocredits)
		if err != nil {
			return err
		}
		reserved, err := query.Money(entry.ReservedDeltaMicrocredits)
		if err != nil {
			return err
		}
		_, applied, err := s.applyEntryTx(ctx, tx, entry, amount, available, reserved)
		if err != nil {
			return err
		}
		if !applied {
			return fmt.Errorf("billing/store: ledger reference %q already exists; refusing to commit order %s", entry.ReferenceKey, order.ID)
		}
	}
	return nil
}

// Scan returns in-flight orders at or before the given instant.
func (s *S) Scan(ctx context.Context, statuses []string, updatedBefore time.Time, limit int) ([]api.Order, error) {
	clause, _ := query.In("status", len(statuses))
	args := append(query.AnyArgs(statuses), sqldb.TimeText(updatedBefore))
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

// ScanCreatedBefore pages the in-flight orders by the explicit (created_at, id)
// cursor, newest first. The cursor is exclusive: the next page starts strictly
// after the last row returned (created_at < cursor OR same created_at and
// smaller id). A zero cursor starts at the newest row. The order is the same
// key the cursor is built from, so every row is visited exactly once across
// pages even when created_at is a shared millisecond.
func (s *S) ScanCreatedBefore(ctx context.Context, statuses []string, beforeCreatedAt time.Time, beforeID string, limit int) ([]api.Order, error) {
	clause, _ := query.In("status", len(statuses))
	statement := selectOrderSQL + " WHERE " + clause
	args := query.AnyArgs(statuses)
	if !beforeCreatedAt.IsZero() {
		stamp := sqldb.TimeText(beforeCreatedAt)
		statement += " AND (created_at < ? OR (created_at = ? AND id < ?))"
		args = append(args, stamp, stamp, beforeID)
	}
	if limit <= 0 {
		limit = 100
	}
	statement += " ORDER BY created_at DESC, id DESC LIMIT ?"
	args = append(args, limit)
	rows, err := s.db.Query(ctx, s.sql(statement), args...)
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

// PublishBatch stores one redeem batch and its codes atomically.
func (s *S) PublishBatch(ctx context.Context, batch api.RedeemBatch) error {
	return s.PublishBatchThen(ctx, batch, nil)
}

// PublishBatchThen is PublishBatch with a callback run last inside the same
// transaction; the batch, its codes and the callback commit or roll back
// together. The plaintext codes exist only in memory for this call: each row
// stores the SHA-256 lookup hash, a short display suffix and an id derived from
// the hash (never from the plaintext).
func (s *S) PublishBatchThen(ctx context.Context, batch api.RedeemBatch, then func(tx.Tx) error) error {
	amount, err := query.Money(batch.Microcredits)
	if err != nil {
		return err
	}
	return s.db.Atomic(ctx, func(tx tx.Tx) error {
		if _, err := tx.Exec(ctx, s.sql(insertBatchSQL),
			batch.ID, batch.CreatedBy, batch.Count, amount, batch.Note, sqldb.TimeText(batch.CreatedAt),
			sqldb.NullableTime(batch.ExpiresAt)); err != nil {
			return err
		}
		for _, code := range batch.Codes {
			hash := redeemCodeHash(code)
			if _, err := tx.Exec(ctx, s.sql(insertCodeSQL),
				batch.ID+"-"+hash[:16], batch.ID, hash, redeemCodeSuffix(code), amount, sqldb.TimeText(batch.CreatedAt)); err != nil {
				return err
			}
		}
		if then != nil {
			return then(tx)
		}
		return nil
	})
}

// redeemCodeSuffixLen is the number of trailing characters kept for the
// administrator list. It is display-only; identity stays the row id / hash.
const redeemCodeSuffixLen = 6

// normalizeStoredCode is the normalisation used before hashing a redeem code.
// The wallet already validates and lowercases presented codes; the store
// repeats the normalisation so a direct store caller and PublishBatch agree on
// the same hash.
func normalizeStoredCode(code string) string {
	return strings.ToLower(strings.TrimSpace(code))
}

// redeemCodeHash is the one hashing rule for redeem codes: a length-prefixed,
// domain-separated SHA-256 (foundation/id.HashHex) of the normalised code. The
// code is a 32-hex-character UUIDv7 value (~74 random bits), so a fast
// unsalted hash is sufficient and no server-side pepper/key management is
// invented here. The plaintext is never stored.
func redeemCodeHash(code string) string {
	return idgen.HashHex("billing.redeem_code", normalizeStoredCode(code))
}

// redeemCodeSuffix keeps the last redeemCodeSuffixLen characters of the
// normalised code for display only. A short test code is kept whole.
func redeemCodeSuffix(code string) string {
	normalized := normalizeStoredCode(code)
	if len(normalized) <= redeemCodeSuffixLen {
		return normalized
	}
	return normalized[len(normalized)-redeemCodeSuffixLen:]
}

// ClaimCode hashes the presented code and marks it redeemed; the conditional
// update is the atomic claim. The same update requires the owning batch to be
// unexpired at `at` (NULL expiry means no expiry), so expired codes can never
// be claimed even under a race with another claimer. The plaintext is not
// looked up or returned: the result carries the stored hash and suffix.
func (s *S) ClaimCode(ctx context.Context, code, userID string, at time.Time) (api.RedeemClaim, error) {
	hash := redeemCodeHash(code)
	stamp := sqldb.TimeText(at)
	affected, err := s.db.Exec(ctx, claimCodeSQL(sqldb.DialectOf(s.db)), userID, stamp, hash, stamp)
	if err != nil {
		return api.RedeemClaim{}, err
	}
	if affected == 0 {
		rows, queryErr := s.db.Query(ctx, s.sql(selectClaimRefusalSQL), hash)
		if queryErr != nil {
			return api.RedeemClaim{}, queryErr
		}
		defer rows.Close()
		if !rows.Next() {
			return api.RedeemClaim{}, api.ErrNotFound
		}
		var redeemedBy, expiresAt string
		var disabled bool
		if scanErr := rows.Scan(&redeemedBy, &disabled, &expiresAt); scanErr != nil {
			return api.RedeemClaim{}, scanErr
		}
		if err := rows.Err(); err != nil {
			return api.RedeemClaim{}, err
		}
		if redeemedBy != "" || disabled {
			return api.RedeemClaim{}, api.ErrInvalidRequest
		}
		if expiresAt != "" {
			expiry, parseErr := sqldb.ParseTimeText(expiresAt)
			if parseErr != nil {
				return api.RedeemClaim{}, parseErr
			}
			if !expiry.After(at) {
				return api.RedeemClaim{}, api.ErrRedeemCodeExpired
			}
		}
		return api.RedeemClaim{}, api.ErrInvalidRequest
	}
	rows, err := s.db.Query(ctx, s.sql(selectClaimedCodeSQL), hash)
	if err != nil {
		return api.RedeemClaim{}, err
	}
	defer rows.Close()
	if !rows.Next() {
		return api.RedeemClaim{}, api.ErrNotFound
	}
	var (
		amount int64
		suffix string
	)
	if err := rows.Scan(&amount, &suffix); err != nil {
		return api.RedeemClaim{}, err
	}
	if err := rows.Err(); err != nil {
		return api.RedeemClaim{}, err
	}
	return api.RedeemClaim{AmountMicrocredits: amount, CodeHash: hash, CodeSuffix: suffix}, nil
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
		usageAvailable, chargeLimitSet            bool
		currencyRate, inputPrice, outputPrice     int64
		cachedPrice, cacheWritePrice, unitPrice   int64
		costInput, costOutput, costCached         *int64
		costCacheWrite, costUnit, costRate        *int64
		costCurrency                              string
		started, settled, refundedAt, created, up string
	)
	if err := rows.Scan(
		&order.ID, &order.UserID, &order.Capability, &order.ModelKey, &order.LogicalModelID,
		&order.ChannelID, &order.ChannelModelID, &order.Quantity, &order.ActualQuantity, &order.Status,
		&order.BillingMode, &usageAvailable, &order.MultiplierBPS,
		&chargeLimitSet, &limit, &reserved, &actual, &refunded,
		&order.InputTokens, &order.OutputTokens, &order.CachedTokens, &order.CacheWriteTokens, &order.ActualDurationMillis,
		&order.ProviderReqID, &order.IdempotencyKey, &order.UncertainReason, &order.RefundIdempotencyKey,
		&order.PriceTierID, &order.PriceTierVersion, &order.UserGroup, &order.PriceCurrency, &currencyRate,
		&order.VideoFormulaTokens, &order.ReferenceVideoDurationMillis, &order.ReferenceVideoPixels,
		&inputPrice, &outputPrice, &cachedPrice, &cacheWritePrice, &unitPrice,
		&costInput, &costOutput, &costCached, &costCacheWrite, &costUnit, &costCurrency, &costRate,
		&started, &settled, &refundedAt, &created, &up,
	); err != nil {
		return api.Order{}, err
	}
	order.UsageAvailable = usageAvailable
	order.ChargeLimitSet = chargeLimitSet
	order.ChargeLimitMicrocredits = limit
	order.ReservedMicrocredits = reserved
	order.ActualMicrocredits = actual
	order.RefundedMicrocredits = refunded
	order.CurrencyRateMicrocredits = currencyRate
	order.InputTokenPriceMicrocredits = inputPrice
	order.OutputTokenPriceMicrocredits = outputPrice
	order.CachedTokenPriceMicrocredits = cachedPrice
	order.CacheWriteTokenPriceMicrocredits = cacheWritePrice
	order.UnitPriceMicrocredits = unitPrice
	order.CostInputTokenPriceMicrocredits = costInput
	order.CostOutputTokenPriceMicrocredits = costOutput
	order.CostCachedTokenPriceMicrocredits = costCached
	order.CostCacheWriteTokenPriceMicrocredits = costCacheWrite
	order.CostUnitPriceMicrocredits = costUnit
	order.CostCurrency = costCurrency
	order.CostCurrencyRateMicrocredits = costRate
	var err error
	if order.StartedAt, err = sqldb.ParseTimeText(started); err != nil {
		return api.Order{}, err
	}
	if order.SettledAt, err = sqldb.ParseTimeText(settled); err != nil {
		return api.Order{}, err
	}
	if order.RefundedAt, err = sqldb.ParseTimeText(refundedAt); err != nil {
		return api.Order{}, err
	}
	if order.CreatedAt, err = sqldb.ParseTimeText(created); err != nil {
		return api.Order{}, err
	}
	if order.UpdatedAt, err = sqldb.ParseTimeText(up); err != nil {
		return api.Order{}, err
	}
	return order, nil
}

// The statements below are the store's whole SQL surface. Three rules apply to
// all of them:
//
//  1. Placeholders are portable `?`; the injected foundation/sqldb handle owns
//     rebinding them to `$n` for Postgres.
//  2. A row lock is added via sqldb.LockRow, never written into a constant: the
//     same statement must run on SQLite, which has no FOR UPDATE.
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

	selectReversalReferenceSQL = `SELECT user_id, order_id, amount_microcredits FROM credit_ledger_entries WHERE reference_key = ?`

	nextEntrySeqSQL = `SELECT COALESCE(MAX(entry_seq), 0) + 1 FROM credit_ledger_entries WHERE user_id = ?`

	updateAccountSQL = `UPDATE credit_accounts
	SET available_microcredits = available_microcredits + ?, reserved_microcredits = reserved_microcredits + ?, version = version + 1
	WHERE user_id = ? AND available_microcredits + ? >= 0 AND reserved_microcredits + ? >= 0`

	insertEntrySQL = `INSERT INTO credit_ledger_entries
	(id, user_id, entry_type, amount_microcredits, available_after, reserved_after, reference_key, order_id, actor_user_id, memo, created_at,
	 available_delta_microcredits, reserved_delta_microcredits, entry_seq)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`

	selectAccountSQL = `SELECT user_id, available_microcredits, reserved_microcredits, version
	FROM credit_accounts WHERE user_id = ?`

	selectEntriesSQL = `SELECT id, user_id, entry_type, amount_microcredits, available_after, reserved_after,
	reference_key, order_id, actor_user_id, memo, created_at,
	available_delta_microcredits, reserved_delta_microcredits FROM credit_ledger_entries`

	insertOrderSQL = `INSERT INTO billing_orders
	(id, user_id, capability, model_key, logical_model_id, channel_id, channel_model_id, quantity, actual_quantity, status, billing_mode, usage_available, multiplier_basis_points,
	 charge_limit_set, charge_limit_microcredits, reserved_microcredits,
	 provider_req_id, idempotency_key, uncertain_reason, refund_idempotency_key,
	 price_tier_id, price_tier_version, user_group, price_currency, currency_rate_microcredits,
	 video_formula_tokens, reference_video_duration_ms, reference_video_pixels,
	 input_token_price_microcredits, output_token_price_microcredits, cached_token_price_microcredits,
	 cache_write_token_price_microcredits, unit_price_microcredits,
	 cost_input_token_price_microcredits, cost_output_token_price_microcredits, cost_cached_token_price_microcredits,
	 cost_cache_write_token_price_microcredits, cost_unit_price_microcredits, cost_currency, cost_currency_rate_microcredits,
	 input_tokens, output_tokens, cached_tokens, cache_write_tokens, actual_duration_ms,
	 created_at, updated_at)
	VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)
	ON CONFLICT (user_id, idempotency_key) WHERE idempotency_key <> '' DO NOTHING`

	selectOrderSQL = `SELECT id, user_id, capability, model_key, logical_model_id, channel_id, channel_model_id, quantity, actual_quantity, status, billing_mode, usage_available,
	multiplier_basis_points, charge_limit_set, charge_limit_microcredits, reserved_microcredits,
	actual_microcredits, refunded_microcredits,
	input_tokens, output_tokens, cached_tokens, cache_write_tokens, actual_duration_ms,
	provider_req_id, idempotency_key, uncertain_reason, refund_idempotency_key,
	price_tier_id, price_tier_version, user_group, price_currency, currency_rate_microcredits,
	video_formula_tokens, reference_video_duration_ms, reference_video_pixels,
	input_token_price_microcredits, output_token_price_microcredits, cached_token_price_microcredits,
	cache_write_token_price_microcredits, unit_price_microcredits,
	cost_input_token_price_microcredits, cost_output_token_price_microcredits, cost_cached_token_price_microcredits,
	cost_cache_write_token_price_microcredits, cost_unit_price_microcredits, cost_currency, cost_currency_rate_microcredits,
	COALESCE(started_at, ''), COALESCE(settled_at, ''), COALESCE(refunded_at, ''),
	created_at, updated_at FROM billing_orders`

	updateOrderSQL = `UPDATE billing_orders SET status = ?, actual_quantity = ?, billing_mode = ?, usage_available = ?,
	actual_microcredits = ?, refunded_microcredits = ?,
	input_tokens = ?, output_tokens = ?, cached_tokens = ?, cache_write_tokens = ?, actual_duration_ms = ?,
	provider_req_id = ?, uncertain_reason = ?, refund_idempotency_key = ?,
	multiplier_basis_points = ?, charge_limit_set = ?, charge_limit_microcredits = ?,
	price_tier_id = ?, price_tier_version = ?, user_group = ?, price_currency = ?, currency_rate_microcredits = ?,
	video_formula_tokens = ?, reference_video_duration_ms = ?, reference_video_pixels = ?,
	input_token_price_microcredits = ?, output_token_price_microcredits = ?, cached_token_price_microcredits = ?,
	cache_write_token_price_microcredits = ?, unit_price_microcredits = ?,
	started_at = ?, settled_at = ?, refunded_at = ?, updated_at = ?
	WHERE id = ? AND status = ?`

	insertBatchSQL = `INSERT INTO redeem_batches (id, created_by, code_count, amount_microcredits, note, created_at, expires_at)
	VALUES (?, ?, ?, ?, ?, ?, ?)`

	insertCodeSQL = `INSERT INTO redeem_codes (id, batch_id, code_hash, code_suffix, amount_microcredits, created_at)
	VALUES (?, ?, ?, ?, ?, ?)`

	// selectClaimRefusalSQL diagnoses why the conditional claim matched no row.
	selectClaimRefusalSQL = `SELECT c.redeemed_by, COALESCE(c.disabled, FALSE), COALESCE(b.expires_at, '')
	FROM redeem_codes c LEFT JOIN redeem_batches b ON b.id = c.batch_id WHERE c.code_hash = ?`

	// selectClaimedCodeSQL reads back the value and display suffix of the row
	// this claim just updated (the caller proved affected = 1).
	selectClaimedCodeSQL = `SELECT amount_microcredits, code_suffix FROM redeem_codes WHERE code_hash = ?`
)

// claimCodeSQL is the atomic claim. The expiry predicate uses the same dialect
// time comparison as the rest of the store and is part of the UPDATE's WHERE
// clause: a batch whose expires_at is at or before `at` cannot be claimed, and
// NULL (never expires) passes. The time comparison is rendered by
// foundation/sqldb rather than as a local SQLite/Postgres branch.
func claimCodeSQL(dialect sqldb.Dialect) string {
	return `UPDATE redeem_codes SET redeemed_by = ?, redeemed_at = ?
	WHERE code_hash = ? AND redeemed_by = '' AND disabled = FALSE
	AND EXISTS (SELECT 1 FROM redeem_batches b
		WHERE b.id = redeem_codes.batch_id
		  AND (b.expires_at IS NULL OR ` + sqldb.TimeAfter("b.expires_at", dialect) + `))`
}
