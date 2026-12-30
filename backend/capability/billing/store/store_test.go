package store

import (
	"context"
	"errors"
		"strings"
	"testing"
	"time"

	"bashart/backend/capability/billing/api"
	"bashart/backend/foundation/tx"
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
		case **int64:
			if row[i] == nil {
				*target = nil
			} else {
				v := row[i].(int64)
				*target = &v
			}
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

func (f *fakeDB) Atomic(ctx context.Context, fn func(tx.Tx) error) error {
	if f.atomicErr != nil {
		return f.atomicErr
	}
	return fn(f)
}

var (
	_ tx.DB = (*fakeDB)(nil)
	_ tx.Tx = (*fakeDB)(nil)
)

func bigOf(value int64) int64 { return value }

// bigPtr returns a non-nil pointer to a microcredit amount, for the nullable
// cost snapshot fields.
func bigPtr(value int64) *int64 {
	return &value
}

// ptrEq reports a non-nil *int64 equal to v, preserving the nil=unknown B8
// semantics rather than treating nil as zero.
func ptrEq(p *int64, v int64) bool { return p != nil && *p == v }

// fixedAt is the instant the injected clock reports. Every timestamp the store
// mints itself must equal it, in every test.
var fixedAt = time.Date(2026, 12, 14, 12, 0, 0, 0, time.UTC)

// fixedClock is the injected wall clock: the store never reads time.Now itself,
// so a test pins every self-minted timestamp.
func fixedClock() time.Time { return fixedAt }

func newStore(t *testing.T) (*S, *fakeDB) {
	t.Helper()
	db := &fakeDB{}
	inner, err := New(Deps{DB: db, Now: fixedClock})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	return inner, db
}

// TestNew_ValidatesPortAndClock fails closed at wiring time: no port and no
// clock is ever papered over with a default. The dialect is carried by the
// injected foundation/sqldb handle, not by this store.
func TestNew_ValidatesPortAndClock(t *testing.T) {
	if _, err := New(Deps{}); !errors.Is(err, ErrMissingDB) {
		t.Fatalf("nil DB accepted: %v", err)
	}
	if _, err := New(Deps{DB: &fakeDB{}}); !errors.Is(err, ErrMissingClock) {
		t.Fatalf("a missing clock fell back to time.Now: %v", err)
	}
	inner, err := New(Deps{DB: &fakeDB{}, Now: fixedClock})
	if err != nil {
		t.Fatalf("valid DB rejected: %v", err)
	}
	if now := inner.now(); !now.Equal(fixedAt) {
		t.Fatalf("clock not injected: %v", now)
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
		// next per-user entry_seq (MAX(entry_seq)+1)
		func() (Rows, error) { return &fakeRows{data: [][]any{{int64(1)}}}, nil },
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
	if account.AvailableMicrocredits != 600 || account.ReservedMicrocredits != 400 {
		t.Fatalf("account = %v/%v", account.AvailableMicrocredits, account.ReservedMicrocredits)
	}
	if account.Version != 3 {
		t.Fatalf("version = %d, want 3", account.Version)
	}
	if len(db.execs) != 3 {
		t.Fatalf("execs = %d, want ensure + update + insert", len(db.execs))
	}
	for _, statement := range db.execs {
		if strings.Contains(statement, "FOR UPDATE") {
			t.Fatalf("a write statement carries a row lock: %v", statement)
		}
	}
	if !strings.Contains(db.queryOut[0], "FOR UPDATE") {
		t.Fatalf("account read is not locked on postgres: %v", db.queryOut[0])
	}
	if strings.Contains(db.queryOut[1], "FOR UPDATE") {
		t.Fatalf("the reference probe must not lock a row it may not own: %v", db.queryOut[1])
	}
	if !strings.Contains(db.queryOut[2], "MAX(entry_seq)") {
		t.Fatalf("the ledger order is not taken from entry_seq: %v", db.queryOut[2])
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
	// The applied deltas are stored on the row so the chain can be verified
	// against the exact movement instead of re-deriving it from the type.
	if insertArgs[11] != int64(-400) || insertArgs[12] != int64(400) {
		t.Fatalf("stored deltas = %v/%v, want -400/400", insertArgs[11], insertArgs[12])
	}
	if insertArgs[13] != int64(1) {
		t.Fatalf("stored entry_seq = %v, want 1", insertArgs[13])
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
	if account.ReservedMicrocredits != 400 || account.Version != 2 {
		t.Fatalf("account = %+v", account)
	}
	if len(db.execs) != 1 {
		t.Fatalf("a replay wrote %d statements", len(db.execs)-1)
	}
}

// TestApply_LocksTheAccountRowOnTheCriticalRead pins the seam: the account read
// inside Apply carries the row-lock suffix for the injected handle's dialect,
// while the reference probe does not lock a row it may not own. The SQLite
// no-FOR-UPDATE rule is covered by the sqldb foundation tests and the real
// SQLite suite.
func TestApply_LocksTheAccountRowOnTheCriticalRead(t *testing.T) {
	db := &fakeDB{}
	db.queryRes = []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{"u1", int64(10), int64(0), int64(1)}}}, nil },
		func() (Rows, error) { return &fakeRows{}, nil },
		func() (Rows, error) { return &fakeRows{data: [][]any{{int64(1)}}}, nil },
	}
	inner, err := New(Deps{DB: db, Now: fixedClock})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	if _, _, err := inner.Apply(context.Background(), api.LedgerEntry{
		ID: "e1", UserID: "u1", EntryType: "redeem", ReferenceKey: "redeem:1",
	}, bigOf(5), bigOf(0)); err != nil {
		t.Fatalf("apply: %v", err)
	}
	if !strings.Contains(db.queryOut[0], "FOR UPDATE") {
		t.Fatalf("the locked account read carries no row lock: %v", db.queryOut[0])
	}
	if strings.Contains(db.queryOut[1], "FOR UPDATE") {
		t.Fatalf("the reference probe must not lock: %v", db.queryOut[1])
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
				{"e1", "u1", "payment_topup", int64(500), int64(500), int64(0), "payment:p1", "p1", "", "", "2026-12-14T12:00:00Z", int64(500), int64(0)},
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
	if !strings.Contains(db.queryOut[1], "IN (?, ?)") {
		t.Fatalf("type filter missing: %v", db.queryOut[1])
	}
	if entries[0].EntryType != "payment_topup" || entries[0].AmountMicrocredits != 500 {
		t.Fatalf("row = %+v", entries[0])
	}
	if entries[0].AvailableDeltaMicrocredits != 500 || entries[0].ReservedDeltaMicrocredits != 0 {
		t.Fatalf("stored deltas = %v/%v, want 500/0",
			entries[0].AvailableDeltaMicrocredits, entries[0].ReservedDeltaMicrocredits)
	}
}

// TestInsert_ReplayLoadsTheStoredOrder is the (user, idempotency_key) gate.
func TestInsert_ReplayLoadsTheStoredOrder(t *testing.T) {
	inner, db := newStore(t)
	db.execOut = []int64{0}
	db.queryRes = []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{
				"o1", "u1", "text", "", "", "", "", int64(0), int64(0), "reserved", "token", true, int64(10000), true, int64(0),
				int64(300), int64(0), int64(0),
				int64(0), int64(0), int64(0), int64(0), int64(0),
				"", "k1", "", "",
				"", int64(0), "default", "CNY", int64(0),
				int64(0), int64(0), int64(0),
				int64(0), int64(0), int64(0), int64(0), int64(0),
				nil, nil, nil, nil, nil, "", nil,
				"", "", "", "2026-12-14T12:00:00Z", "2026-12-14T12:00:00Z",
			}}}, nil
		},
	}
	order, created, err := inner.Insert(context.Background(), api.Order{ID: "o2", UserID: "u1", IdempotencyKey: "k1"})
	if err != nil {
		t.Fatalf("insert: %v", err)
	}
	if created {
		t.Fatal("a replay was reported as a new order")
	}
	if order.ID != "o1" || order.ReservedMicrocredits != 300 {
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
		t.Fatalf("update is not status-guarded: %v", db.execs[0])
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
	// The atomic claim carries the hash lookup and the expiry gate; the plaintext
	// never appears in the statement or its arguments.
	claimSQL := db.execs[0]
	if !strings.Contains(claimSQL, "code_hash = ?") || !strings.Contains(claimSQL, "expires_at IS NULL") ||
		strings.Contains(claimSQL, "code = ?") {
		t.Fatalf("claim statement = %v", claimSQL)
	}
	if args := db.execArgs[0]; len(args) != 4 || args[2] != redeemCodeHash("code") || args[2] == "code" {
		t.Fatalf("claim args = %v, want hash lookup arg", args)
	}
	second, db2 := newStore(t)
	db2.execOut = []int64{0}
	db2.queryRes = []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{"u2", false, ""}}}, nil },
	}
	if _, err := second.ClaimCode(context.Background(), "code", "u1", fixedAt); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("want ErrInvalidRequest, got %v", err)
	}
	expired, db3 := newStore(t)
	db3.execOut = []int64{0}
	db3.queryRes = []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{"", false, "2026-12-14T11:00:00Z"}}}, nil },
	}
	if _, err := expired.ClaimCode(context.Background(), "code", "u1", fixedAt); !errors.Is(err, api.ErrRedeemCodeExpired) {
		t.Fatalf("want ErrRedeemCodeExpired, got %v", err)
	}
	// A disabled code is refused as invalid even if its batch has also expired.
	disabled, db4 := newStore(t)
	db4.execOut = []int64{0}
	db4.queryRes = []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{"", true, "2026-12-14T11:00:00Z"}}}, nil },
	}
	if _, err := disabled.ClaimCode(context.Background(), "code", "u1", fixedAt); !errors.Is(err, api.ErrInvalidRequest) {
		t.Fatalf("disabled expired code: want ErrInvalidRequest, got %v", err)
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
	if !strings.Contains(statement, "status IN (?, ?)") || !strings.Contains(statement, "updated_at <= ?") {
		t.Fatalf("scan statement = %v", statement)
	}
}

// TestStoreErrors_ArePropagated keeps driver failures visible to the caller.
func TestStoreErrors_ArePropagated(t *testing.T) {
	inner, db := newStore(t)
	db.queryErr = errors.New("connection reset")
	if _, _, err := inner.Apply(context.Background(), api.LedgerEntry{ReferenceKey: "k"}, bigOf(0), bigOf(0)); err == nil {
		t.Fatal("apply failure swallowed")
	}
}

// TestCommitTransition_ZeroRowsLeavesTheLedgerUntouched pins the order of
// operations of the atomic transition: the status-guarded UPDATE runs first and
// when it affects no row the commit returns ErrIllegalTransition without
// issuing any ledger statement. On Postgres the guard is what blocks the
// concurrent loser of the double-refund race.
func TestCommitTransition_ZeroRowsLeavesTheLedgerUntouched(t *testing.T) {
	inner, db := newStore(t)
	db.execOut = []int64{0}
	_, err := inner.CommitTransition(context.Background(), "reserved",
		api.Order{ID: "o1", UserID: "u1", Status: "refunded"},
		[]api.LedgerEntry{{
			ID: "e1", UserID: "u1", EntryType: "order_refund", ReferenceKey: "order:o1:refund:k1",
			AmountMicrocredits: bigOf(300), AvailableDeltaMicrocredits: bigOf(300), ReservedDeltaMicrocredits: bigOf(-300),
		}})
	if !errors.Is(err, api.ErrIllegalTransition) {
		t.Fatalf("err = %v, want ErrIllegalTransition", err)
	}
	if len(db.execs) != 1 {
		t.Fatalf("execs = %d, want only the guarded order UPDATE", len(db.execs))
	}
	if len(db.queryOut) != 0 {
		t.Fatalf("queries = %d, want 0 (no ledger work after a failed guard)", len(db.queryOut))
	}
	if !strings.Contains(db.execs[0], "AND status = ?") {
		t.Fatalf("update is not status-guarded: %v", db.execs[0])
	}
}

// TestCommitNew_ReplayAppliesNoLedgerEntry pins the reserve replay: an
// (user_id, idempotency_key) conflict reads the stored order and never reaches
// the ledger.
func TestCommitNew_ReplayAppliesNoLedgerEntry(t *testing.T) {
	inner, db := newStore(t)
	db.execOut = []int64{0}
	db.queryRes = []func() (Rows, error){
		func() (Rows, error) {
			return &fakeRows{data: [][]any{{
				"o1", "u1", "text", "", "", "", "", int64(0), int64(0), "reserved", "token", true, int64(10000), true, int64(0),
				int64(300), int64(0), int64(0),
				int64(0), int64(0), int64(0), int64(0), int64(0),
				"", "k1", "", "",
				"", int64(0), "default", "CNY", int64(0),
				int64(0), int64(0), int64(0),
				int64(0), int64(0), int64(0), int64(0), int64(0),
				nil, nil, nil, nil, nil, "", nil,
				"", "", "", "2026-12-14T12:00:00Z", "2026-12-14T12:00:00Z",
			}}}, nil
		},
	}
	stored, created, err := inner.CommitNew(context.Background(),
		api.Order{ID: "o2", UserID: "u1", IdempotencyKey: "k1"},
		[]api.LedgerEntry{{
			ID: "e1", UserID: "u1", EntryType: "order_reserve", ReferenceKey: "order:o2:reserve",
			AmountMicrocredits: bigOf(300), AvailableDeltaMicrocredits: bigOf(-300), ReservedDeltaMicrocredits: bigOf(300),
		}})
	if err != nil {
		t.Fatalf("commit new replay: %v", err)
	}
	if created {
		t.Fatal("a replay was reported as created")
	}
	if stored.ID != "o1" || stored.ReservedMicrocredits != 300 {
		t.Fatalf("stored order = %+v", stored)
	}
	if len(db.execs) != 1 || len(db.queryOut) != 1 {
		t.Fatalf("replay touched execs=%d queries=%d, want 1/1 (insert + stored read)", len(db.execs), len(db.queryOut))
	}
}

// TestCommitNew_AppliesOrderAndStoresEntryDeltas checks the atomic new-order
// commit issues the order INSERT and the ledger entry on the same handle and
// stores the entry's signed deltas and per-user sequence on the row.
func TestCommitNew_AppliesOrderAndStoresEntryDeltas(t *testing.T) {
	inner, db := newStore(t)
	db.execOut = []int64{1, 1, 1, 1} // insert order, ensure account, update account, insert entry
	db.queryRes = []func() (Rows, error){
		func() (Rows, error) { return &fakeRows{data: [][]any{{"u1", int64(1000), int64(0), int64(1)}}}, nil },
		func() (Rows, error) { return &fakeRows{}, nil },
		func() (Rows, error) { return &fakeRows{data: [][]any{{int64(1)}}}, nil },
	}
	order := api.Order{
		ID: "o1", UserID: "u1", Capability: "text", Status: "reserved", IdempotencyKey: "k1",
		BillingMode: "token", UsageAvailable: true, MultiplierBPS: 10000,
		CreatedAt: fixedAt, UpdatedAt: fixedAt,
	}
	order.ReservedMicrocredits = bigOf(300)
	entry := api.LedgerEntry{
		ID: "e1", UserID: "u1", EntryType: "order_reserve", ReferenceKey: "order:o1:reserve", OrderID: "o1",
		AmountMicrocredits: bigOf(300), CreatedAt: fixedAt,
		AvailableDeltaMicrocredits: bigOf(-300), ReservedDeltaMicrocredits: bigOf(300),
	}
	stored, created, err := inner.CommitNew(context.Background(), order, []api.LedgerEntry{entry})
	if err != nil || !created {
		t.Fatalf("commit new: created=%v err=%v", created, err)
	}
	if stored.ID != "o1" || stored.ReservedMicrocredits != 300 {
		t.Fatalf("stored order = %+v", stored)
	}
	if len(db.execs) != 4 {
		t.Fatalf("execs = %d, want order insert + ensure + account update + entry insert", len(db.execs))
	}
	insertArgs := db.execArgs[3]
	if insertArgs[11] != int64(-300) || insertArgs[12] != int64(300) {
		t.Fatalf("entry stored deltas = %v/%v, want -300/300", insertArgs[11], insertArgs[12])
	}
	if insertArgs[13] != int64(1) {
		t.Fatalf("entry stored entry_seq = %v, want 1", insertArgs[13])
	}
}
