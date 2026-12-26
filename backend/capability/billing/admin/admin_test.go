package admin

import (
	"context"
	"errors"
	"math/big"
	"strconv"
	"testing"

	"bashart/backend/capability/billing/api"
	"bashart/backend/foundation/errclass"
)

type fakeLedger struct {
	accounts map[string]api.Account
	errByID  map[string]error
	err      error
	readIDs  []string
	total    int64
}

func (f *fakeLedger) Account(_ context.Context, userID string) (api.Account, error) {
	f.readIDs = append(f.readIDs, userID)
	if f.err != nil {
		return api.Account{}, f.err
	}
	if err, ok := f.errByID[userID]; ok {
		return api.Account{}, err
	}
	return f.accounts[userID], nil
}

func (f *fakeLedger) TotalsByUserIDs(_ context.Context, userIDs []string) (map[string]api.AdminUserTotals, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make(map[string]api.AdminUserTotals, len(userIDs))
	for _, id := range userIDs {
		out[id] = api.AdminUserTotals{}
	}
	return out, nil
}

func (f *fakeLedger) TotalAvailableMicrocredits(_ context.Context) (big.Int, error) {
	if f.err != nil {
		return big.Int{}, f.err
	}
	var total big.Int
	total.SetInt64(f.total)
	return total, nil
}

func accountOf(userID string, available, reserved int64, version int64) api.Account {
	var a, r big.Int
	a.SetInt64(available)
	r.SetInt64(reserved)
	return api.Account{
		UserID:                userID,
		AvailableMicrocredits: a,
		ReservedMicrocredits:  r,
		Version:               version,
	}
}

// TestNew_RequiresLedger fails closed on an incomplete dependency statement.
func TestNew_RequiresLedger(t *testing.T) {
	if _, err := New(Deps{}); err == nil {
		t.Fatal("empty Deps accepted")
	}
	if _, err := New(Deps{Ledger: &fakeLedger{}}); err != nil {
		t.Fatalf("valid Deps refused: %v", err)
	}
}

// TestSnapshots_TrimsDeduplicatesAndSkipsEmpty proves only distinct, trimmed IDs
// reach the ledger, once each, in input order.
func TestSnapshots_TrimsDeduplicatesAndSkipsEmpty(t *testing.T) {
	ledger := &fakeLedger{accounts: map[string]api.Account{
		"u1": accountOf("u1", 100, 20, 3),
		"u2": accountOf("u2", 0, 5, 1),
	}}
	svc, err := New(Deps{Ledger: ledger})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	accounts, err := svc.Snapshots(context.Background(), []string{" u1 ", "", "   ", "u2", "u1", " u1"})
	if err != nil {
		t.Fatalf("snapshots: %v", err)
	}
	if len(ledger.readIDs) != 2 || ledger.readIDs[0] != "u1" || ledger.readIDs[1] != "u2" {
		t.Fatalf("ledger reads = %v, want one read each for u1 and u2", ledger.readIDs)
	}
	if len(accounts) != 2 {
		t.Fatalf("accounts = %+v, want 2", accounts)
	}
	if got := accounts["u1"]; got.UserID != "u1" || got.AvailableMicrocredits.Int64() != 100 ||
		got.ReservedMicrocredits.Int64() != 20 || got.Version != 3 {
		t.Fatalf("u1 account = %+v", got)
	}
	if got := accounts["u2"]; got.UserID != "u2" || got.AvailableMicrocredits.Int64() != 0 ||
		got.ReservedMicrocredits.Int64() != 5 || got.Version != 1 {
		t.Fatalf("u2 account = %+v", got)
	}
}

// TestSnapshots_EmptyInputNeverReadsLedger pins the empty-input behavior.
func TestSnapshots_EmptyInputNeverReadsLedger(t *testing.T) {
	ledger := &fakeLedger{}
	svc, err := New(Deps{Ledger: ledger})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	for _, input := range [][]string{nil, {}, {"", "  "}} {
		accounts, err := svc.Snapshots(context.Background(), input)
		if err != nil {
			t.Fatalf("snapshots(%v): %v", input, err)
		}
		if accounts == nil || len(accounts) != 0 {
			t.Fatalf("snapshots(%v) = %+v, want non-nil empty map", input, accounts)
		}
	}
	if len(ledger.readIDs) != 0 {
		t.Fatalf("empty inputs reached the ledger: %v", ledger.readIDs)
	}
}

// TestSnapshots_OmitsMissingAccounts proves an absent billing account row is
// omitted (never fabricated as a zero balance), whether the port reports it as
// a zero-version snapshot or as a classified not-found error.
func TestSnapshots_OmitsMissingAccounts(t *testing.T) {
	ledger := &fakeLedger{
		accounts: map[string]api.Account{
			"u1": accountOf("u1", 42, 0, 1),
			"u2": {UserID: "u2"}, // billing store's absent-row shape (version 0)
		},
		errByID: map[string]error{
			"u3": api.ErrNotFound,
			"u4": errclass.NewError(errclass.ClassNotFound, "billing.not_found", "not found"),
		},
	}
	svc, err := New(Deps{Ledger: ledger})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	accounts, err := svc.Snapshots(context.Background(), []string{"u1", "u2", "u3", "u4"})
	if err != nil {
		t.Fatalf("snapshots: %v", err)
	}
	if len(accounts) != 1 {
		t.Fatalf("accounts = %+v, want only u1", accounts)
	}
	first := accounts["u1"]
	if first.AvailableMicrocredits.Int64() != 42 {
		t.Fatalf("u1 available = %s, want 42", first.AvailableMicrocredits.String())
	}
}

// TestSnapshots_CapsNormalizedIDs pins the 100-ID bound before any read.
func TestSnapshots_CapsNormalizedIDs(t *testing.T) {
	ledger := &fakeLedger{}
	svc, err := New(Deps{Ledger: ledger})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	ids := make([]string, maxAccounts)
	for i := range ids {
		ids[i] = "u" + strconv.Itoa(i)
	}
	if _, err := svc.Snapshots(context.Background(), ids); err != nil {
		t.Fatalf("%d distinct IDs refused: %v", maxAccounts, err)
	}
	if len(ledger.readIDs) != maxAccounts {
		t.Fatalf("ledger reads = %d, want %d", len(ledger.readIDs), maxAccounts)
	}
	// Duplicates and blanks do not consume the budget; 101 distinct IDs do.
	ledger.readIDs = nil
	withNoise := append([]string{"", " ", "u0"}, ids...)
	if _, err := svc.Snapshots(context.Background(), withNoise); err != nil {
		t.Fatalf("duplicates and blanks consumed the cap: %v", err)
	}
	ledger.readIDs = nil
	tooMany := make([]string, maxAccounts+1)
	for i := range tooMany {
		tooMany[i] = "u" + strconv.Itoa(i)
	}
	_, err = svc.Snapshots(context.Background(), tooMany)
	if errclass.ClassOf(err) != errclass.ClassInvalid || errclass.Code(err) != "billing.admin.accounts" {
		t.Fatalf("over-cap error = %v, want ClassInvalid billing.admin.accounts", err)
	}
	if len(ledger.readIDs) != 0 {
		t.Fatalf("over-cap request reached the ledger: %v", ledger.readIDs)
	}
}

// TestOverviewTotal_SumsAvailableBalance pins the aggregate available balance
// returned by the facade, excluding reserved credits (the ledger seam owns
// that projection).
func TestOverviewTotal_SumsAvailableBalance(t *testing.T) {
	ledger := &fakeLedger{total: 123_456}
	svc, err := New(Deps{Ledger: ledger})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	total, err := svc.OverviewTotal(context.Background())
	if err != nil {
		t.Fatalf("overview total: %v", err)
	}
	if total.Int64() != 123_456 {
		t.Fatalf("overview total = %s, want 123456", total.String())
	}
}

// TestOverviewTotal_EmptyAccountSetIsZero proves an empty account set returns
// zero rather than a fabricated balance.
func TestOverviewTotal_EmptyAccountSetIsZero(t *testing.T) {
	ledger := &fakeLedger{}
	svc, err := New(Deps{Ledger: ledger})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	total, err := svc.OverviewTotal(context.Background())
	if err != nil {
		t.Fatalf("overview total: %v", err)
	}
	if total.Cmp(new(big.Int)) != 0 {
		t.Fatalf("overview total = %s, want zero", total.String())
	}
}

// TestOverviewTotal_NotFoundYieldsZero proves a not-found / empty read degrades
// to zero instead of surfacing an error.
func TestOverviewTotal_NotFoundYieldsZero(t *testing.T) {
	ledger := &fakeLedger{err: api.ErrNotFound}
	svc, err := New(Deps{Ledger: ledger})
	if err != nil {
		t.Fatalf("new: %v", err)
	}
	total, err := svc.OverviewTotal(context.Background())
	if err != nil {
		t.Fatalf("overview total: %v", err)
	}
	if total.Cmp(new(big.Int)) != 0 {
		t.Fatalf("overview total = %s, want zero", total.String())
	}
}

// TestOverviewTotal_ClassifiesStoreFailures proves every non-not-found ledger
// failure becomes one ClassUnavailable billing.store error.
func TestOverviewTotal_ClassifiesStoreFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"raw", errors.New("connection reset")},
		{"classified", api.ErrStoreUnavailable},
		{"invalid from store", api.ErrInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ledger := &fakeLedger{err: tc.err}
			svc, err := New(Deps{Ledger: ledger})
			if err != nil {
				t.Fatalf("new: %v", err)
			}
			_, err = svc.OverviewTotal(context.Background())
			if errclass.ClassOf(err) != errclass.ClassUnavailable || errclass.Code(err) != "billing.store" {
				t.Fatalf("error = %v, want ClassUnavailable billing.store", err)
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("error %v lost its cause %v", err, tc.err)
			}
		})
	}
}

// TestSnapshots_ClassifiesStoreFailures proves every non-not-found ledger
// failure becomes one ClassUnavailable billing.store error.
func TestSnapshots_ClassifiesStoreFailures(t *testing.T) {
	for _, tc := range []struct {
		name string
		err  error
	}{
		{"raw", errors.New("connection reset")},
		{"classified", api.ErrStoreUnavailable},
		{"invalid from store", api.ErrInvalidRequest},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ledger := &fakeLedger{err: tc.err}
			svc, err := New(Deps{Ledger: ledger})
			if err != nil {
				t.Fatalf("new: %v", err)
			}
			_, err = svc.Snapshots(context.Background(), []string{"u1"})
			if errclass.ClassOf(err) != errclass.ClassUnavailable || errclass.Code(err) != "billing.store" {
				t.Fatalf("error = %v, want ClassUnavailable billing.store", err)
			}
			if !errors.Is(err, tc.err) {
				t.Fatalf("error %v lost its cause %v", err, tc.err)
			}
		})
	}
}
