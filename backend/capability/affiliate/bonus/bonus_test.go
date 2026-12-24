package bonus

import (
	"context"
	"errors"
	"math/big"
	"testing"
	"time"

	"bashart/backend/capability/affiliate/api"
)

type fakePolicy struct {
	policy api.BonusPolicy
	err    error
}

func (f *fakePolicy) Policy(_ context.Context) (api.BonusPolicy, error) {
	return f.policy, f.err
}

type fakeGrantStore struct {
	grants    []api.BonusGrantRecord
	insertErr error
}

func (f *fakeGrantStore) InsertGrant(_ context.Context, record api.BonusGrantRecord) (bool, error) {
	if f.insertErr != nil {
		return false, f.insertErr
	}
	for _, existing := range f.grants {
		if existing.ReferenceKey == record.ReferenceKey {
			return false, nil
		}
	}
	f.grants = append(f.grants, record)
	return true, nil
}

func (f *fakeGrantStore) GrantRecordByType(_ context.Context, userID, grantType string) (api.BonusGrantRecord, error) {
	for i := len(f.grants) - 1; i >= 0; i-- {
		if f.grants[i].UserID == userID && f.grants[i].GrantType == grantType {
			return f.grants[i], nil
		}
	}
	return api.BonusGrantRecord{}, nil
}

func (f *fakeGrantStore) CheckinRecord(_ context.Context, userID, day string) (api.BonusGrantRecord, error) {
	for i := len(f.grants) - 1; i >= 0; i-- {
		g := f.grants[i]
		if g.UserID == userID && g.GrantType == api.GrantTypeCheckin && g.GrantDay == day {
			return g, nil
		}
	}
	return api.BonusGrantRecord{}, nil
}

type fakeLedger struct {
	requests []api.BonusCreditRequest
	applied  []bool
	err      error
}

func (f *fakeLedger) CreditBonus(_ context.Context, req api.BonusCreditRequest) (api.CreditResult, error) {
	if f.err != nil {
		return api.CreditResult{}, f.err
	}
	f.requests = append(f.requests, req)
	applied := true
	if len(f.applied) > 0 {
		applied = f.applied[0]
		f.applied = f.applied[1:]
	}
	return api.CreditResult{Applied: applied}, nil
}

func newTestT(policy *fakePolicy, store *fakeGrantStore, ledger *fakeLedger) *T {
	seq := 0
	inner, err := New(Deps{
		Policy: policy,
		Store:  store,
		Ledger: ledger,
		Now:    func() time.Time { return time.Date(2026, 12, 24, 8, 0, 0, 0, time.UTC) },
		NewID: func() (string, error) {
			seq++
			return "id-" + string(rune('0'+seq)), nil
		},
	})
	if err != nil {
		panic(err)
	}
	return inner
}

func TestOnRegisteredCreditsOnce(t *testing.T) {
	policy := &fakePolicy{policy: api.BonusPolicy{SignupBonusMicrocredits: 100}}
	store := &fakeGrantStore{}
	ledger := &fakeLedger{}
	inner := newTestT(policy, store, ledger)

	ctx := context.Background()
	if err := inner.OnRegistered(ctx, "u1"); err != nil {
		t.Fatalf("OnRegistered: %v", err)
	}
	if len(ledger.requests) != 1 || len(store.grants) != 1 {
		t.Fatalf("credits=%d records=%d, want 1 each", len(ledger.requests), len(store.grants))
	}
	if ledger.requests[0].ReferenceKey != "signup:u1" {
		t.Fatalf("reference = %q", ledger.requests[0].ReferenceKey)
	}
	if ledger.requests[0].AmountMicrocredits.Int64() != 100 {
		t.Fatalf("amount = %d", ledger.requests[0].AmountMicrocredits.Int64())
	}

	// Replay: no second credit, no second record.
	if err := inner.OnRegistered(ctx, "u1"); err != nil {
		t.Fatalf("replay OnRegistered: %v", err)
	}
	if len(ledger.requests) != 1 || len(store.grants) != 1 {
		t.Fatalf("after replay credits=%d records=%d, want 1 each", len(ledger.requests), len(store.grants))
	}
}

func TestOnRegisteredDisabledNoOp(t *testing.T) {
	policy := &fakePolicy{policy: api.BonusPolicy{SignupBonusMicrocredits: 0}}
	store := &fakeGrantStore{}
	ledger := &fakeLedger{}
	inner := newTestT(policy, store, ledger)

	if err := inner.OnRegistered(context.Background(), "u1"); err != nil {
		t.Fatalf("OnRegistered: %v", err)
	}
	if len(ledger.requests) != 0 || len(store.grants) != 0 {
		t.Fatalf("disabled signup wrote credits=%d records=%d", len(ledger.requests), len(store.grants))
	}
}

func TestCheckinSameDayIdempotent(t *testing.T) {
	policy := &fakePolicy{policy: api.BonusPolicy{CheckinBonusMicrocredits: 20}}
	store := &fakeGrantStore{}
	ledger := &fakeLedger{}
	inner := newTestT(policy, store, ledger)
	ctx := context.Background()

	first, err := inner.Checkin(ctx, "u1")
	if err != nil {
		t.Fatalf("Checkin: %v", err)
	}
	if !first.Granted || first.AmountMicrocredits.Int64() != 20 || first.CheckinDate != "2026-12-24" {
		t.Fatalf("first grant = %+v", first)
	}
	if len(ledger.requests) != 1 || len(store.grants) != 1 {
		t.Fatalf("credits=%d records=%d, want 1 each", len(ledger.requests), len(store.grants))
	}

	second, err := inner.Checkin(ctx, "u1")
	if err != nil {
		t.Fatalf("replay Checkin: %v", err)
	}
	if second.Granted || !second.AlreadyClaimed {
		t.Fatalf("second grant = %+v, want already-claimed", second)
	}
	if len(ledger.requests) != 1 || len(store.grants) != 1 {
		t.Fatalf("after replay credits=%d records=%d, want 1 each", len(ledger.requests), len(store.grants))
	}
}

func TestCheckinDisabledNoOp(t *testing.T) {
	policy := &fakePolicy{policy: api.BonusPolicy{CheckinBonusMicrocredits: 0}}
	store := &fakeGrantStore{}
	ledger := &fakeLedger{}
	inner := newTestT(policy, store, ledger)

	grant, err := inner.Checkin(context.Background(), "u1")
	if err != nil {
		t.Fatalf("Checkin: %v", err)
	}
	if grant.Granted || grant.AmountMicrocredits.Sign() != 0 {
		t.Fatalf("disabled checkin grant = %+v", grant)
	}
	if len(ledger.requests) != 0 || len(store.grants) != 0 {
		t.Fatalf("disabled checkin wrote credits=%d records=%d", len(ledger.requests), len(store.grants))
	}
}

func TestBonusStatusReportsGranted(t *testing.T) {
	policy := &fakePolicy{policy: api.BonusPolicy{SignupBonusMicrocredits: 100, CheckinBonusMicrocredits: 20}}
	store := &fakeGrantStore{grants: []api.BonusGrantRecord{
		{ID: "g1", UserID: "u1", GrantType: api.GrantTypeSignup, GrantDay: "2026-12-23", ReferenceKey: "signup:u1", AmountMicrocredits: *big.NewInt(100)},
		{ID: "g2", UserID: "u1", GrantType: api.GrantTypeCheckin, GrantDay: "2026-12-24", ReferenceKey: "checkin:u1:2026-12-24", AmountMicrocredits: *big.NewInt(20)},
	}}
	ledger := &fakeLedger{}
	inner := newTestT(policy, store, ledger)

	status, err := inner.BonusStatus(context.Background(), "u1")
	if err != nil {
		t.Fatalf("BonusStatus: %v", err)
	}
	if !status.SignupGranted || !status.CheckinToday || !status.CheckinClaimed {
		t.Fatalf("status = %+v", status)
	}
	if status.SignupBonusMicrocredits != 100 || status.CheckinBonusMicrocredits != 20 {
		t.Fatalf("policy amounts = %+v", status)
	}
}

func TestOnRegisteredPropagatesLedgerFailure(t *testing.T) {
	policy := &fakePolicy{policy: api.BonusPolicy{SignupBonusMicrocredits: 100}}
	store := &fakeGrantStore{}
	ledger := &fakeLedger{err: errors.New("ledger down")}
	inner := newTestT(policy, store, ledger)

	if err := inner.OnRegistered(context.Background(), "u1"); !errors.Is(err, api.ErrStoreUnavailable) {
		t.Fatalf("OnRegistered error = %v, want ErrStoreUnavailable", err)
	}
}
