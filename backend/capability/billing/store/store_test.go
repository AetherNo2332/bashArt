package store

import (
	"context"
	"errors"
	"math/big"
	"strings"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
)

type fakeRows struct {
	data [][]any
	i    int
	err  error
}

func (f *fakeRows) Next() bool { f.i++; return f.i <= len(f.data) }
func (f *fakeRows) Scan(dest ...any) error {
	row := f.data[f.i-1]
	for i := range dest {
		switch target := dest[i].(type) {
		case *string:
			*target = row[i].(string)
		case *int64:
			*target = row[i].(int64)
		case *bool:
			*target = row[i].(bool)
		default:
			return errors.New("unexpected scan target")
		}
	}
	return nil
}
func (f *fakeRows) Err() error   { return f.err }
func (f *fakeRows) Close() error { return nil }

type fakeDB struct {
	execs     []string
	execArgs  [][]any
	execOut   []int64
	queryOut  []string
	queryRes  []func() (Rows, error)
	execErr   error
	queryErr  error
	atomicErr error
}

func (f *fakeDB) Exec(_ context.Context, statement string, args ...any) (int64, error) {
	f.execs = append(f.execs, statement)
	f.execArgs = append(f.execArgs, args)
	if f.execErr != nil {
		return 0, f.execErr
	}
	if len(f.execOut) == 0 {
		return 1, nil
	}
	next := f.execOut[0]
	f.execOut = f.execOut[1:]
	return next, nil
}

func (f *fakeDB) Query(_ context.Context, statement string, args ...any) (Rows, error) {
	f.queryOut = append(f.queryOut, statement)
	if f.queryErr != nil {
		return nil, f.queryErr
	}
	if len(f.queryRes) == 0 {
		return &fakeRows{}, nil
	}
	next := f.queryRes[0]
	f.queryRes = f.queryRes[1:]
	return next()
}

func (f *fakeDB) Atomic(ctx context.Context, fn func(DB) error) error {
	if f.atomicErr != nil {
		return f.atomicErr
	}
	return fn(f)
}

func bigOf(value int64) big.Int {
	var out big.Int
	out.SetInt64(value)
	return out
}

// fixedAt is the instant the injected clock reports. Every timestamp the store
// mints itself must equal it, in every test.
var fixedAt = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

// fixedClock is the injected wall clock: the store never reads time.Now itself,
// so a test pins every self-minted timestamp.
func fixedClock() time.Time { return fixedAt }

func newStore(t *testing.T) (*S, *fakeDB) {
	t.Helper()
	db := &fakeDB{}
	inner, err := New(Deps{DB: db, Dialect: Postgres, Now: fixedClock})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner, db
}

// TestNew_ValidatesPortDialectAndClock fails closed at wiring time: no port, no
// clock and no unknown dialect is ever papered over with a default.
func TestNew_ValidatesPortDialectAndClock(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, ErrMissingDB) {
		t.Fatalf("nil DB accepted: %v", err)
	}
	if _, err := New(Deps{DB: &fakeDB{}}); !errors.Is(err, ErrMissingClock) {
		t.Fatalf("a missing clock fell back to time.Now: %v", err)
	}
	if _, err := New(Deps{DB: &fakeDB{}, Dialect: "oracle", Now: fixedClock}); !errors.Is(err, ErrUnknownDialect) {
		t.Fatalf("unknown dialect accepted: %v", err)
	}
	inner, err := New(Deps{DB: &fakeDB{}, Now: fixedClock})
	if err != nil || inner.dialect != Postgres {
		t.Fatalf("default dialect = %v, %v", inner.dialect, err)
	}
	if now := inner.now(); !now.Equal(fixedAt) {
		t.Fatalf("clock not injected: %v", now)
	}
	if WrapSQL(nil, SQLite) == nil {
		t.Fatal("WrapSQL returned nil")
	}
}

// TestApply_WritesTheEntryWithTheAccountSnapshots is the single ledger landing
// point: the row carries the exact available/reserved after the movement, and on
// Postgres the account row is locked before the reference probe so the
// check-then-update cannot interleave.
func TestApply_WritesTheEntryWithTheAccountSnapshots(t *testing.T) {
	inner, db := newStore(t)
	db.queryRes = []func() (Rows, error){
		// locked account read: the movement below is computed from this row
		func() (Rows, error) { return &fakeRows{data: [][]any{{"u1", int64(1000), int64(0), int64(2)}}}, nil },
		// reference key is new
		func() (Rows, error) { return &fakeRows{}, nil },
	}
	at := time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)
	account, applied, err := inner.Apply(context.Background(), api.LedgerEntry{
		ID: "e1", UserID: "u1", EntryType: "order_reserve", ReferenceKey: "order:o1:reserve",
		OrderID: "o1", ActorUserID: "u1", Memo: "hold", CreatedAt: at,
		AmountMicrocredits: bigOf(400),
	}, bigOf(-400), bigOf(400))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !applied {
		t.Fatal("a fresh reference key was treated as a replay")
	}
	if account.AvailableMicrocredits.Int64() != 600 || account.ReservedMicrocredits.Int64() != 400 {
		t.Fatalf("account = %s/%s", account.AvailableMicrocredits.String(), account.ReservedMicrocredits.String())
	}
	if account.Version != 3 {
		t.Fatalf("version = %d, want 3", account.Version)
	}
	if len(db.execs) != 3 {
		t.Fatalf("execs = %d, want ensure + update + insert", len(db.execs))
	}
	for _, statement := range db.execs {
		if strings.Contains(statement, "?") {
			t.Fatalf("statement not rebound: %s", statement)
		}
		if strings.Contains(statement, "FOR UPDATE") {
			t.Fatalf("a write statement carries a row lock: %s", statement)
		}
	}
	if !strings.Contains(db.queryOut[0], "FOR UPDATE") {
		t.Fatalf("account read is not locked on postgres: %s", db.queryOut[0])
	}
	if strings.Contains(db.queryOut[1], "FOR UPDATE") {
		t.Fatalf("the reference probe must not lock a row it may not own: %s", db.queryOut[1])
	}
	insertArgs := db.execArgs[2]
	if insertArgs[0] != "e1" || insertArgs[2] != "order_reserve" || insertArgs[3] != int64(400) {
		t.Fatalf("insert args = %#v", insertArgs)
	}
	if insertArgs[4] != int64(600) || insertArgs[5] != int64(400) {
		t.Fatalf("snapshots = %v/%v", insertArgs[4], insertArgs[5])
	}
	if insertArgs[6] != "order:o1:reserve" {
		t.Fatalf("reference key = %v", insertArgs[6])
	}
}

// TestApply_ReplayReturnsWithoutWriting is the unique reference_key gate.
func TestApply_ReplayReturnsWithoutWriting(t *testing.T) {
	inner, db := newStore(t)
	db.queryRes = []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{"u1", int64(600), int64(400), int64(2)}}}, nil },
		func() (Rows, error) { return &fakeRows{data: [][]any{{"order:o1:reserve"}}}, nil },
	}
	account, applied, err := inner.Apply(context.Background(), api.LedgerEntry{
		ID: "e2", UserID: "u1", EntryType: "order_reserve", ReferenceKey: "order:o1:reserve",
	}, bigOf(-400), bigOf(400))
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if applied {
		t.Fatal("a duplicate reference key was applied twice")
	}
	if account.ReservedMicrocredits.Int64() != 400 || account.Version != 2 {
		t.Fatalf("account = %+v", account)
	}
	if len(db.execs) != 1 {
		t.Fatalf("a replay wrote %d statements", len(db.execs)-1)
	}
}

// TestApply_LocksTheAccountRowOnlyOnPostgres pins the dialect rule at the store
// seam: SQLite must never receive FOR UPDATE (it is a syntax error there).
func TestApply_LocksTheAccountRowOnlyOnPostgres(t *testing.T) {
	for _, tc := range []struct {
		dialect Dialect
		want    bool
	}{
		{Postgres, true},
		{SQLite, false},
	} {
		t.Run(string(tc.dialect), func(t *testing.T) {
			db := &fakeDB{}
			db.queryRes = []func() (Rows, error){
				func() (Rows, error) { return &fakeRows{data: [][]any{{"u1", int64(10), int64(0), int64(1)}}}, nil },
				func() (Rows, error) { return &fakeRows{}, nil },
			}
			inner, err := New(Deps{DB: db, Dialect: tc.dialect, Now: fixedClock})
			if err != nil {
				t.Fatalf("new: %v", err)
			}
			if _, _, err := inner.Apply(context.Background(), api.LedgerEntry{
				ID: "e1", UserID: "u1", EntryType: "redeem", ReferenceKey: "redeem:1",
			}, bigOf(5), bigOf(0)); err != nil {
				t.Fatalf("apply: %v", err)
			}
			locked := false
			for _, statement := range append(append([]string{}, db.queryOut...), db.execs...) {
				if strings.Contains(statement, "FOR UPDATE") {
					locked = true
				}
			}
			if locked != tc.want {
				t.Fatalf("dialect %s rendered FOR UPDATE = %v, want %v (%v)", tc.dialect, locked, tc.want, db.queryOut)
			}
		})
	}
}

// TestApply_RefusesToDriveTheBalanceNegative is the database-level overdraw
// guard.
func TestApply_RefusesToDriveTheBalanceNegative(t *testing.T) {
	inner, db := newStore(t)
	db.execOut = []int64{1, 0} // ensure account ok, update tripped the guard
	db.queryRes = []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{}, nil },
	}
	if _, _, err := inner.Apply(context.Background(), api.LedgerEntry{
		ID: "e3", UserID: "u1", EntryType: "order_reserve", ReferenceKey: "k3",
	}, bigOf(-999), bigOf(999)); !errors.Is(err, api.ErrInsufficientCredits) {
		t.Fatalf("want ErrInsufficientCredits, got %v", err)
	}
}

// TestEntries_FiltersByTypeList keeps the income aggregate in the wallet, not in
// SQL.
func TestEntries_FiltersByTypeList(t *testing.T) {
	inner, db := newStore(t)
	db.queryRes = []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{int64(2)}}}, nil },
		func() (Rows, error) {
			return &fakeRows{data: [][]any{
				{"e1", "u1", "payment_topup", int64(500), int64(500), int64(0), "payment:p1", "p1", "", "", "2026-12-14T12:00:00Z"},
			}}, nil
		},
	}
	entries, total, err := inner.Entries(context.Background(), "u1", []string{"payment_topup", "referral_commission"}, 10, 0)
	if err != nil {
		t.Fatalf("entries: %v", err)
	}
	if total != 2 || len(entries) != 1 {
		t.Fatalf("entries = %d/%d", total, len(entries))
	}
	if !strings.Contains(db.queryOut[1], "IN ($2, $3)") {
		t.Fatalf("type filter missing: %s", db.queryOut[1])
	}
	if entries[0].EntryType != "payment_topup" || entries[0].AmountMicrocredits.Int64() != 500 {
		t.Fatalf("row = %+v", entries[0])
	}
}

// TestInsert_ReplayLoadsTheStoredOrder is the (user, idempotency_key) gate.
func TestInsert_ReplayLoadsTheStoredOrder(t *testing.T) {
	inner, db := newStore(t)
	db.execOut = []int64{0}
	db.queryRes = []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{"o1", "u1", "text", "reserved", int64(10000), true, int64(0),
				int64(300), int64(0), int64(0), "", "k1", "",
				"", "", "", "2026-12-14T12:00:00Z", "2026-12-14T12:00:00Z"}}}, nil
		},
	}
	order, created, err := inner.Insert(context.Background(), api.Order{ID: "o2", UserID: "u1", IdempotencyKey: "k1"})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if created {
		t.Fatal("a replay was reported as a new order")
	}
	if order.ID != "o1" || order.ReservedMicrocredits.Int64() != 300 {
		t.Fatalf("stored order = %+v", order)
	}
}

// TestUpdate_RefusesAStaleStatus is the conditional update.
func TestUpdate_RefusesAStaleStatus(t *testing.T) {
	inner, db := newStore(t)
	db.execOut = []int64{0}
	if _, err := inner.Update(context.Background(), api.Order{ID: "o1", Status: "settled"}, "reserved"); !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("want ErrIllegalTransition, got %v", err)
	}
	if !strings.Contains(db.execs[0], "AND status = $") && !strings.Contains(db.execs[0], "AND status = ?") {
		t.Fatalf("update is not status-guarded: %s", db.execs[0])
	}
}

// TestClaimCode_DistinguishesMissingFromRedeemed keeps the redeem errors apart.
func TestClaimCode_DistinguishesMissingFromRedeemed(t *testing.T) {
	inner, db := newStore(t)
	db.execOut = []int64{0}
	db.queryRes = []func() (Rows, error){func() (Rows, error) { return &fakeRows{}, nil }}
	if _, err := inner.ClaimCode(context.Background(), "code", "u1", fixedAt); !errors.Is(err, api.ErrNotFound) {
		t.Fatalf("want ErrNotFound, got %v", err)
	}
	second, db2 := newStore(t)
	db2.execOut = []int64{0}
	db2.queryRes = []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{int64(10), "u2"}}}, nil },
	}
	if _, err := second.ClaimCode(context.Background(), "code", "u1", fixedAt); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
}

// TestAdvance_LocksThePaymentOrderRowOnlyOnPostgres is the second critical read:
// the payment order is locked on Postgres before the conditional write and the
// stock release, and SQLite never sees the clause.
func TestAdvance_LocksThePaymentOrderRowOnlyOnPostgres(t *testing.T) {
	for _, tc := range []struct {
		dialect Dialect
		want    bool
	}{
		{Postgres, true},
		{SQLite, false},
	} {
		t.Run(string(tc.dialect), func(t *testing.T) {
			db := &fakeDB{}
			db.queryRes = []func() (Rows, error){
				func() (Rows, error) {
					return &fakeRows{data: [][]any{{
						"p1", "u1", "prod", "testpay", "", int64(1000), "CNY", "pending",
						int64(0), true, "k1", "2026-12-14T12:00:00Z", "2026-12-14T12:00:00Z",
					}}}, nil
				},
			}
			inner, err := New(Deps{DB: db, Dialect: tc.dialect, Now: fixedClock})
			if err != nil {
				t.Fatalf("new: %v", err)
			}
			stored, err := inner.Advance(context.Background(), api.PaymentOrder{
				ID: "p1", Status: "paid", StockReserved: true, UpdatedAt: fixedAt,
			}, "pending")
			if err != nil {
				t.Fatalf("advance: %v", err)
			}
			if stored.Status != "paid" {
				t.Fatalf("stored = %+v", stored)
			}
			locked := strings.Contains(db.queryOut[0], "FOR UPDATE")
			if locked != tc.want {
				t.Fatalf("dialect %s rendered FOR UPDATE = %v, want %v (%s)", tc.dialect, locked, tc.want, db.queryOut[0])
			}
		})
	}
}

// TestRecord_StampsTheInjectedClock keeps the commission row deterministic.
func TestRecord_StampsTheInjectedClock(t *testing.T) {
	inner, db := newStore(t)
	recorded, err := inner.Record(context.Background(), api.CommissionRequest{
		ReferrerUserID: "u-ref", ReferredUserID: "u-new", OrderID: "o1",
		BaseMicrocredits: bigOf(1000), ReferenceKey: "order:o1:commission",
	})
	if err != nil {
		t.Fatalf("record: %v", err)
	}
	if !recorded {
		t.Fatal("a fresh commission was reported as a replay")
	}
	if len(db.execArgs) != 1 {
		t.Fatalf("execs = %d", len(db.execArgs))
	}
	if got := db.execArgs[0][6]; got != "2026-12-14T12:00:00Z" {
		t.Fatalf("created_at = %v, want the injected clock", got)
	}
}

// TestRecordReconciliation_StampsEveryRowWithTheInjectedClock pins the run
// header and every item to the same injected instant.
func TestRecordReconciliation_StampsEveryRowWithTheInjectedClock(t *testing.T) {
	inner, db := newStore(t)
	if err := inner.RecordReconciliation(context.Background(), api.ReconcileReport{
		Day: "2026-12-14", RunID: "run-1", Checked: 3, Mismatched: 2,
		Items: []string{"missing_order||ref-1", "amount_mismatch|p1|local 100 provider 200"},
	}); err != nil {
		t.Fatalf("record: %v", err)
	}
	if len(db.execArgs) != 3 {
		t.Fatalf("execs = %d, want run + 2 items", len(db.execArgs))
	}
	for i, args := range db.execArgs {
		if got := args[len(args)-1]; got != "2026-12-14T12:00:00Z" {
			t.Fatalf("statement %d created_at = %v, want the injected clock", i, got)
		}
	}
	if db.execArgs[1][0] != "run-1-0" || db.execArgs[2][0] != "run-1-1" {
		t.Fatalf("item ids = %v/%v", db.execArgs[1][0], db.execArgs[2][0])
	}
	if db.execArgs[1][2] != "" || db.execArgs[2][2] != "p1" {
		t.Fatalf("item payment order ids = %v/%v", db.execArgs[1][2], db.execArgs[2][2])
	}
	if db.execArgs[1][3] != "missing_order" || db.execArgs[2][3] != "amount_mismatch" {
		t.Fatalf("item kinds = %v/%v", db.execArgs[1][3], db.execArgs[2][3])
	}
}

// TestCreate_RefusesAProductWithoutStock keeps the stock reserve.
func TestCreate_RefusesAProductWithoutStock(t *testing.T) {
	inner, db := newStore(t)
	db.execOut = []int64{1, 0}
	err := error(nil)
	_, _, err = inner.Create(context.Background(), api.PaymentOrder{
		ID: "p1", UserID: "u1", ProductID: "prod", Provider: "testpay", IdempotencyKey: "k",
	})
	if !errors.Is(err, api.ErrLimitExceeded) {
		t.Fatalf("want ErrLimitExceeded, got %v", err)
	}
}

// TestScan_UsesStatusesAndCutoff pins the patrol query shape.
func TestScan_UsesStatusesAndCutoff(t *testing.T) {
	inner, db := newStore(t)
	inner.Scan(context.Background(), []string{"reserved", "running"}, time.Unix(0, 0).UTC(), 10)
	if len(db.queryOut) != 1 {
		t.Fatalf("queries = %d", len(db.queryOut))
	}
	statement := db.queryOut[0]
	if !strings.Contains(statement, "status IN ($1, $2)") || !strings.Contains(statement, "updated_at <= $3") {
		t.Fatalf("scan statement = %s", statement)
	}
}

// TestStoreErrors_ArePropagated keeps driver failures visible to the caller.
func TestStoreErrors_ArePropagated(t *testing.T) {
	inner, db := newStore(t)
	db.queryErr = errors.New("connection reset")
	if _, err := inner.ActivePayments(context.Background(), "u1"); err == nil {
		t.Fatal("query failure swallowed")
	}
	if _, _, err := inner.Apply(context.Background(), api.LedgerEntry{ReferenceKey: "k"}, bigOf(0), bigOf(0)); err == nil {
		t.Fatal("apply failure swallowed")
	}
}
